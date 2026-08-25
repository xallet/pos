// Package drivemounter is the standalone Organizer Package for drive-backed
// disk mounts. It owns rclone/FUSE processes; xalletd owns drive identity,
// authorization, desired state, and the public mount record.
package drivemounter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"

	driveprotocol "github.com/akive/xallet/backend/protocol/drive"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const (
	DefaultPluginID      = "xallet.io/drive-mounter"
	DefaultPluginVersion = "0.1.0"
)

type Process interface {
	PID() int
	Identity() string
	Alive() bool
	Stop(context.Context) error
}

type ProcessFactory interface {
	Start(command, directory string, args ...string) (Process, error)
}

type CommandRunner interface {
	Run(context.Context, string, string, ...string) ([]byte, error)
}

type Config struct {
	PluginID       string
	Version        string
	ProcessFactory ProcessFactory
	Runner         CommandRunner
}

type Handler struct {
	config    Config
	mu        sync.Mutex
	processes map[string]Process
	mounts    map[string]driveprotocol.Request
}

func NewHandler(config Config) *Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.ProcessFactory == nil {
		config.ProcessFactory = execProcessFactory{}
	}
	if config.Runner == nil {
		config.Runner = execCommandRunner{}
	}
	return &Handler{config: config, processes: make(map[string]Process), mounts: make(map[string]driveprotocol.Request)}
}

func (h *Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

func (h *Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, errors.New("drive Organizer Package received an unexpected plugin id"))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, errors.New("drive Organizer Package requires an Organizer invocation"))
	}
	if request.Operation == pluginprotocol.OperationHealth {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "drive Organizer is ready"})
	}
	if request.Operation != pluginprotocol.OperationApply && request.Operation != pluginprotocol.OperationRemove {
		return pluginprotocol.ErrorResponse(request, errors.New("drive Organizer supports apply, remove, and health"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	if len(request.Intent) == 0 {
		return pluginprotocol.ErrorResponse(request, errors.New("drive intent is required"))
	}
	var input driveprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("drive intent is invalid"))
	}
	if request.Operation == pluginprotocol.OperationApply {
		input.Operation = driveprotocol.OperationMount
	} else {
		input.Operation = driveprotocol.OperationUnmount
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	var response driveprotocol.Response
	var err error
	if input.Operation == driveprotocol.OperationMount {
		response, err = h.mount(input)
	} else {
		response, err = h.unmount(ctx, input)
	}
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("drive Organizer operation failed"))
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("drive Organizer response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: response.Status, Payload: payload})
}

func (h *Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityHealth},
		Provides:     []string{"storage.mount"}, Permissions: []string{"process", "filesystem:write"},
	}
}

func (h *Handler) mount(request driveprotocol.Request) (driveprotocol.Response, error) {
	remote := driveRemote(request.Provider, request.RootFolder)
	h.mu.Lock()
	if process := h.processes[request.DiskID]; process != nil && process.Alive() {
		h.mu.Unlock()
		return driveprotocol.Response{}, errors.New("drive mount is already active")
	}
	delete(h.processes, request.DiskID)
	h.mu.Unlock()
	if err := os.MkdirAll(request.MountPoint, 0o700); err != nil {
		return driveprotocol.Response{}, err
	}
	process, err := h.config.ProcessFactory.Start("rclone", request.MountPoint, "mount", remote, request.MountPoint, "--vfs-cache-mode", "off")
	if err != nil {
		return driveprotocol.Response{}, err
	}
	h.mu.Lock()
	h.processes[request.DiskID] = process
	h.mounts[request.DiskID] = request
	h.mu.Unlock()
	return driveprotocol.Response{
		Protocol: driveprotocol.Version, RequestID: request.RequestID, OK: true,
		Status: "mounted", Adapter: "rclone", Remote: remote, MountPoint: request.MountPoint,
		PID: process.PID(), Identity: process.Identity(),
	}, nil
}

func (h *Handler) unmount(ctx context.Context, request driveprotocol.Request) (driveprotocol.Response, error) {
	h.mu.Lock()
	process := h.processes[request.DiskID]
	delete(h.processes, request.DiskID)
	delete(h.mounts, request.DiskID)
	h.mu.Unlock()
	if process != nil && process.Alive() {
		if err := process.Stop(ctx); err != nil {
			return driveprotocol.Response{}, err
		}
	}
	// On Windows, stopping the rclone process releases the mounted drive;
	// Unix-like hosts use the platform FUSE unmount command as a second step.
	if runtime.GOOS != "windows" {
		if _, err := h.config.Runner.Run(ctx, request.MountPoint, "fusermount", "-u", request.MountPoint); err != nil {
			return driveprotocol.Response{}, err
		}
	}
	return driveprotocol.Response{
		Protocol: driveprotocol.Version, RequestID: request.RequestID, OK: true,
		Status: "unmounted", Adapter: "rclone", Remote: driveRemote(request.Provider, request.RootFolder), MountPoint: request.MountPoint,
	}, nil
}

func (h *Handler) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	h.mu.Lock()
	processes := make([]Process, 0, len(h.processes))
	for _, process := range h.processes {
		processes = append(processes, process)
	}
	mounts := make(map[string]driveprotocol.Request, len(h.mounts))
	for diskID, request := range h.mounts {
		mounts[diskID] = request
	}
	h.processes = make(map[string]Process)
	h.mounts = make(map[string]driveprotocol.Request)
	h.mu.Unlock()
	var stopErr error
	for _, process := range processes {
		if process != nil && process.Alive() {
			if err := process.Stop(ctx); err != nil && stopErr == nil {
				stopErr = err
			}
		}
	}
	if runtime.GOOS != "windows" {
		for _, request := range mounts {
			if _, err := h.config.Runner.Run(ctx, request.MountPoint, "fusermount", "-u", request.MountPoint); err != nil && stopErr == nil {
				stopErr = err
			}
		}
	}
	return stopErr
}

func driveRemote(provider, rootFolder string) string {
	remote := strings.TrimSpace(provider)
	if strings.TrimSpace(rootFolder) != "" {
		remote += ":" + strings.TrimSpace(rootFolder)
	}
	return remote
}

type execProcessFactory struct{}

func (execProcessFactory) Start(command, directory string, args ...string) (Process, error) {
	cmd := exec.Command(command, args...)
	cmd.Dir = directory
	cmd.Env = os.Environ()
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	process := &execProcess{cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(process.done)
	}()
	return process, nil
}

type execProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *execProcess) PID() int { return p.cmd.Process.Pid }

func (p *execProcess) Identity() string { return "pid:" + strconv.Itoa(p.PID()) }

func (p *execProcess) Alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *execProcess) Stop(ctx context.Context) error {
	if !p.Alive() {
		return nil
	}
	if err := p.cmd.Process.Kill(); err != nil {
		return err
	}
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type execCommandRunner struct{}

func (execCommandRunner) Run(ctx context.Context, directory, command string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = directory
	return cmd.CombinedOutput()
}
