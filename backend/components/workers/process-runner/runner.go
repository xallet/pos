// Package processrunner is the standalone Worker Package for native
// long-running processes. xalletd owns desired state and authorization; this
// Package owns the operating-system process handle and lifecycle.
package processrunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	processprotocol "github.com/akive/xallet/backend/protocol/process"
	workerprotocol "github.com/akive/xallet/backend/protocol/worker"
	hostexec "github.com/akive/xallet/backend/sdk/hostexec"
)

const (
	DefaultPluginID      = "xallet.io/process-runner"
	DefaultPluginVersion = "0.1.0"
)

type NativeProcess interface {
	PID() int
	Identity() string
	Alive() bool
	Wait() error
	Stop(context.Context, time.Duration) error
	ExitCode() *int
}

type ProcessStarter interface {
	Start(context.Context, string, string, []string) (NativeProcess, error)
}

type EnforcedProcessStarter interface {
	StartWithEnforcement(context.Context, string, string, []string, hostprotocol.ProcessEnforcement) (NativeProcess, error)
}

type ExecStarter struct{}

func (starter ExecStarter) Start(ctx context.Context, directory, command string, args []string) (NativeProcess, error) {
	return starter.start(ctx, directory, command, args)
}

func (starter ExecStarter) StartWithEnforcement(ctx context.Context, directory, command string, args []string, enforcement hostprotocol.ProcessEnforcement) (NativeProcess, error) {
	if err := enforcement.Validate(); err != nil {
		return nil, err
	}
	return starter.start(ctx, directory, command, args, enforcement)
}

func (ExecStarter) start(ctx context.Context, directory, command string, args []string, enforcement ...hostprotocol.ProcessEnforcement) (NativeProcess, error) {
	if strings.TrimSpace(command) == "" {
		return nil, errors.New("process command is required")
	}
	selected := hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: "unknown", Mechanism: "legacy-starter"}
	if len(enforcement) > 0 {
		selected = enforcement[0]
	}
	process, err := hostexec.Command(ctx, directory, command, args, selected)
	if err != nil {
		return nil, err
	}
	if err := process.Start(); err != nil {
		return nil, err
	}
	native := &execProcess{process: process.Process, command: process, done: make(chan struct{})}
	if selected.Mode == hostprotocol.ProcessEnforcementOSSandbox && selected.Mechanism == "job-object" {
		release, err := hostexec.AttachProcess(native.process)
		if err != nil {
			_ = native.process.Kill()
			_, _ = native.process.Wait()
			return nil, err
		}
		native.release = release
	}
	go native.wait()
	return native, nil
}

type execProcess struct {
	process *os.Process
	command *exec.Cmd
	done    chan struct{}

	mu       sync.RWMutex
	exited   bool
	exitErr  error
	exitCode *int
	release  func()
}

func (p *execProcess) wait() {
	err := p.command.Wait()
	p.mu.Lock()
	p.exited = true
	p.exitErr = err
	if exitErr, ok := err.(*exec.ExitError); ok {
		code := exitErr.ExitCode()
		p.exitCode = &code
	} else if err == nil {
		code := 0
		p.exitCode = &code
	}
	p.mu.Unlock()
	if p.release != nil {
		p.release()
	}
	close(p.done)
}

func (p *execProcess) PID() int {
	if p == nil || p.process == nil {
		return 0
	}
	return p.process.Pid
}

func (p *execProcess) Identity() string {
	if p == nil {
		return ""
	}
	return "pid:" + strconv.Itoa(p.PID())
}

func (p *execProcess) Alive() bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	exited := p.exited
	p.mu.RUnlock()
	return !exited
}

func (p *execProcess) Wait() error {
	if p == nil {
		return errors.New("process is unavailable")
	}
	<-p.done
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.exitErr
}

func (p *execProcess) ExitCode() *int {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.exitCode == nil {
		return nil
	}
	value := *p.exitCode
	return &value
}

func (p *execProcess) Stop(ctx context.Context, timeout time.Duration) error {
	if p == nil || p.process == nil {
		return errors.New("process is unavailable")
	}
	if !p.Alive() {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := p.process.Signal(os.Interrupt); err != nil {
		if killErr := p.process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			return killErr
		}
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.done:
		return nil
	case <-timer.C:
		if err := p.process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
		return nil
	case <-ctx.Done():
		if err := p.process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return errors.Join(ctx.Err(), err)
		}
		return ctx.Err()
	}
}

type Config struct {
	PluginID string
	Version  string
	Starter  ProcessStarter
}

type Handler struct {
	config Config
	mu     sync.Mutex
	items  map[string]NativeProcess
	serial atomic.Uint64
}

func NewHandler(config Config) *Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.Starter == nil {
		config.Starter = ExecStarter{}
	}
	return &Handler{config: config, items: make(map[string]NativeProcess)}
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Worker Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindWorker {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("process Worker supports Worker operations, not %s", request.Kind))
	}
	if request.Operation == pluginprotocol.OperationHealth {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "process Worker is ready"})
	}
	if request.Operation != pluginprotocol.OperationApply && request.Operation != pluginprotocol.OperationObserve && request.Operation != pluginprotocol.OperationRemove {
		return pluginprotocol.ErrorResponse(request, errors.New("process Worker supports apply, observe, remove, and health"))
	}
	enforcement := hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: "unknown", Mechanism: "legacy-permit"}
	if request.Operation == pluginprotocol.OperationApply {
		nativeIntent, selectedEnforcement, err := validateAuthorization(request)
		if err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		enforcement = selectedEnforcement
		if strings.TrimSpace(request.Command) == "" {
			return pluginprotocol.ErrorResponse(request, errors.New("Worker process command is required"))
		}
		request.Command = nativeIntent.Command
		request.WorkDir = nativeIntent.WorkDir
	}

	key := processKey(request)
	var result processprotocol.LifecycleResponse
	var err error
	switch request.Operation {
	case pluginprotocol.OperationApply:
		result, err = h.start(ctx, request, key, enforcement)
	case pluginprotocol.OperationObserve:
		result, err = h.status(request, key)
	case pluginprotocol.OperationRemove:
		result, err = h.stop(ctx, request, key)
	}
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("process Worker operation failed"))
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("process Worker response encoding failed"))
	}
	status := result.Status
	if status == "" {
		status = "stopped"
	}
	pluginResult := pluginprotocol.Result{
		Status: status, Message: "process Worker " + status, Payload: payload,
		Observation: h.observation(request, result),
	}
	if event := lifecycleEvent(request, result); event != nil {
		pluginResult.Events = []workerprotocol.Event{*event}
	}
	return pluginprotocol.NewResponse(request, pluginResult)
}

func (h *Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"worker"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceAction, pluginprotocol.SurfaceEventSource},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityHealth},
		Provides:     []string{"worker.local-process"}, Permissions: []string{"process"},
	}
}

func lifecycleEvent(request pluginprotocol.Request, result processprotocol.LifecycleResponse) *workerprotocol.Event {
	status := strings.TrimSpace(result.Status)
	eventType := ""
	switch request.Operation {
	case pluginprotocol.OperationApply:
		if status == "running" {
			eventType = "worker.started"
		}
	case pluginprotocol.OperationRemove:
		if status == "stopped" {
			eventType = "worker.stopped"
		}
	case pluginprotocol.OperationObserve:
		if status == "stopped" && result.Exited {
			eventType = "worker.exited"
		}
	}
	if eventType == "" {
		return nil
	}
	workerID := strings.TrimSpace(request.WorkerID)
	if workerID == "" {
		workerID = strings.TrimSpace(request.LoadID)
	}
	if workerID == "" {
		workerID = "worker:process/" + request.RequestID
	}
	packageID := strings.TrimSpace(request.PackageID)
	if packageID == "" {
		packageID = DefaultPluginID
	}
	event := workerprotocol.NewEvent(
		request.RequestID+":"+eventType, eventType, packageID, workerID, status,
		"process Worker "+status, result.ObservedAt,
		map[string]any{"operation": request.Operation},
	)
	return &event
}

func (h *Handler) start(ctx context.Context, request pluginprotocol.Request, key string, enforcement hostprotocol.ProcessEnforcement) (processprotocol.LifecycleResponse, error) {
	h.mu.Lock()
	if existing := h.items[key]; existing != nil && existing.Alive() {
		result := h.response(request, existing, "running")
		h.mu.Unlock()
		return result, nil
	}
	var process NativeProcess
	var err error
	if starter, ok := h.config.Starter.(EnforcedProcessStarter); ok {
		process, err = starter.StartWithEnforcement(ctx, request.WorkDir, request.Command, append([]string(nil), request.Args...), enforcement)
	} else {
		process, err = h.config.Starter.Start(ctx, request.WorkDir, request.Command, append([]string(nil), request.Args...))
	}
	if err != nil {
		h.mu.Unlock()
		return processprotocol.LifecycleResponse{}, err
	}
	h.items[key] = process
	h.mu.Unlock()
	return h.response(request, process, "running"), nil
}

func (h *Handler) status(request pluginprotocol.Request, key string) (processprotocol.LifecycleResponse, error) {
	h.mu.Lock()
	process := h.items[key]
	h.mu.Unlock()
	if process == nil {
		return processprotocol.LifecycleResponse{Protocol: processprotocol.Version, RequestID: request.RequestID, OK: true, Status: "stopped", Exited: true}, nil
	}
	status := "running"
	if !process.Alive() {
		status = "stopped"
	}
	return h.response(request, process, status), nil
}

func (h *Handler) stop(ctx context.Context, request pluginprotocol.Request, key string) (processprotocol.LifecycleResponse, error) {
	h.mu.Lock()
	process := h.items[key]
	h.mu.Unlock()
	if process == nil {
		return processprotocol.LifecycleResponse{Protocol: processprotocol.Version, RequestID: request.RequestID, OK: true, Status: "stopped", Exited: true}, nil
	}
	if err := process.Stop(ctx, 10*time.Second); err != nil {
		return processprotocol.LifecycleResponse{}, err
	}
	h.mu.Lock()
	if h.items[key] == process {
		delete(h.items, key)
	}
	h.mu.Unlock()
	return h.response(request, process, "stopped"), nil
}

func (h *Handler) response(request pluginprotocol.Request, process NativeProcess, status string) processprotocol.LifecycleResponse {
	return processprotocol.LifecycleResponse{
		Protocol: processprotocol.Version, RequestID: request.RequestID, OK: true,
		Status: status, PID: process.PID(), Identity: process.Identity(),
		Alive: process.Alive(), Exited: !process.Alive(), ExitCode: process.ExitCode(),
	}
}

func (h *Handler) observation(request pluginprotocol.Request, result processprotocol.LifecycleResponse) *pluginprotocol.Observation {
	workerID := strings.TrimSpace(request.WorkerID)
	if workerID == "" {
		workerID = strings.TrimSpace(request.LoadID)
	}
	if workerID == "" {
		workerID = "worker:process/" + strconv.FormatUint(h.serial.Add(1), 10)
	}
	// The process-runner is the execution Package, but the observed Worker can
	// represent a different declarative target Package. Keep the latter in the
	// graph while retaining the former for protocol and authorization identity.
	packageID := strings.TrimSpace(request.TargetPackageID)
	if packageID == "" {
		packageID = strings.TrimSpace(request.PackageID)
	}
	if packageID == "" {
		packageID = h.config.PluginID
	}
	health := "healthy"
	if result.Status == "stopped" && !result.Exited {
		health = "unknown"
	}
	return &pluginprotocol.Observation{ResourceCount: 1, ReadyCount: boolCount(result.Alive), Workers: []pluginprotocol.WorkerObservation{{
		ID: workerID, PackageID: packageID, BuilderPackageID: strings.TrimSpace(request.BuilderPackageID), Status: result.Status, Health: health, Ownership: "managed",
		ObservedAt: time.Now().UTC(),
	}}}
}

func processKey(request pluginprotocol.Request) string {
	if value := strings.TrimSpace(request.WorkerID); value != "" {
		return value
	}
	if value := strings.TrimSpace(request.LoadID); value != "" {
		return value
	}
	return request.RequestID
}

func validateAuthorization(request pluginprotocol.Request) (hostprotocol.ProcessIntent, hostprotocol.ProcessEnforcement, error) {
	if request.Authorization == nil {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution requires a Host authorization context")
	}
	if err := request.Authorization.Validate(); err != nil {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker authorization is invalid")
	}
	if !request.Authorization.AllowsAction() {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution is not authorized")
	}
	if request.Authorization.RequestID != request.RequestID || request.Authorization.PackageID != request.PackageID ||
		request.Authorization.NodeID != request.NodeID || request.Authorization.WorkerID != request.WorkerID ||
		(request.Authorization.PocketID != "" && request.Authorization.PocketID != request.PocketID) ||
		(request.Authorization.ItemID != "" && request.Authorization.ItemID != request.ItemID) {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker authorization does not match this process")
	}
	if !request.Authorization.AllowsCapability(string(hostprotocol.CapabilityProcessSpawn)) {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker authorization does not allow Host process spawning")
	}
	if strings.TrimSpace(request.ApprovalID) == "" {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution requires an approval")
	}
	if request.Authorization.Decision == packageprotocol.AuthorizationApproved && request.Authorization.ApprovalID != request.ApprovalID {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution approval does not match Host authorization")
	}
	nativeIntent, enforcement, err := validateHostProcessDecision(request)
	if err != nil {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, err
	}
	return nativeIntent, enforcement, nil
}

func validateHostProcessDecision(request pluginprotocol.Request) (hostprotocol.ProcessIntent, hostprotocol.ProcessEnforcement, error) {
	if strings.TrimSpace(request.LoadID) == "" {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution requires a Load identity")
	}
	intent := hostprotocol.ProcessIntent{Command: request.Command, Args: append([]string(nil), request.Args...), WorkDir: request.WorkDir}
	for _, decision := range request.HostDecisions {
		if decision.Capability != hostprotocol.CapabilityProcessSpawn {
			continue
		}
		nativeIntent, enforcement, err := hostprotocol.PermittedProcessLaunch(
			decision, *request.Authorization, request.PackageID, request.NodeID,
			request.WorkerID, request.LoadID, intent, time.Now().UTC(),
		)
		if err != nil {
			return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker Host process permit is invalid")
		}
		return nativeIntent, enforcement, nil
	}
	return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution requires a Host process permit")
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

// Close stops all process handles before the Package exits.
func (h *Handler) Close(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	processes := make([]NativeProcess, 0, len(h.items))
	for key, process := range h.items {
		processes = append(processes, process)
		delete(h.items, key)
	}
	h.mu.Unlock()
	var firstErr error
	for _, process := range processes {
		if err := process.Stop(ctx, 5*time.Second); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
