package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	"github.com/akive/xallet/backend/sdk/installerprobe"
	"github.com/akive/xallet/backend/sdk/permissionprobe"
)

type HostLoadStatus string

const (
	HostLoadReady              HostLoadStatus = "ready"
	HostLoadPackageRequired    HostLoadStatus = "package_required"
	HostLoadPermissionRequired HostLoadStatus = "permission_required"
	HostLoadUnsupported        HostLoadStatus = "unsupported"
)

type HostLoad struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Package      string         `json:"package"`
	Binary       string         `json:"binary"`
	Capabilities []string       `json:"capabilities"`
	Permissions  []string       `json:"permissions,omitempty"`
	Status       HostLoadStatus `json:"status"`
	Message      string         `json:"message,omitempty"`
	Path         string         `json:"path,omitempty"`
	CheckedAt    time.Time      `json:"checkedAt"`
}

type hostLoadDefinition struct {
	ID           string
	Name         string
	Package      string
	Binary       string
	Capabilities []string
	Permissions  []string
	Platforms    []string
}

// PackageAdapter is the host boundary for Manager-owned package setup.
// Verification is always safe; installation is only called after the caller
// has crossed its explicit approval gate.
type PackageAdapter interface {
	Verify(context.Context, string, string, string) (bool, error)
	Install(context.Context, string, PocketPackage) error
}

// BuilderRecipeProvider is the optional Manager capability used to resolve
// Builder installation hints. The selected Installer Manager Package owns the
// catalogue; the kernel only filters its provider-neutral recipes by observed
// Manager Package.
type BuilderRecipeProvider interface {
	BuilderRecipes(context.Context, string) ([]installerprotocol.BuilderRecipe, error)
}

// UnavailablePackageAdapter is the kernel default when no installer Manager
// Package is selected. It keeps prerequisite reconciliation honest: the
// runtime may report that a package is missing, but it cannot execute native
// installer commands without a composed Manager Package.
type UnavailablePackageAdapter struct{}

func (UnavailablePackageAdapter) Verify(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (UnavailablePackageAdapter) Install(context.Context, string, PocketPackage) error {
	return errors.New("installer Manager Package is not selected")
}

type packageCommandRunner func(context.Context, string, []string) ([]byte, error)

type packageActionCommandRunner struct {
	run packageCommandRunner
}

func (r packageActionCommandRunner) Run(ctx context.Context, command string, args ...string) ([]byte, error) {
	return r.run(ctx, command, args)
}

// HostPackageAdapter maps a Manager package declaration to the host package
// manager. Native managers preserve package names as command arguments. The
// shell manager instead executes the declaration's explicit command recipe.
type HostPackageAdapter struct {
	LookPath packageLookPath
	Run      packageCommandRunner
}

type packageLookPath func(string) (string, error)

func (a HostPackageAdapter) Verify(_ context.Context, _ string, packageName, binary string) (bool, error) {
	return a.actions().Verify(context.Background(), packageName, binary)
}

func (a HostPackageAdapter) Install(ctx context.Context, managerID string, pkg PocketPackage) error {
	packageName := strings.TrimSpace(pkg.Name)
	if packageName == "" {
		return fmt.Errorf("package name is required")
	}
	var command string
	var args []string
	if pkg.Install != nil {
		command = pkg.Install.Command
		args = append([]string(nil), pkg.Install.Args...)
	}
	if err := a.actions().Change(ctx, managerID, installerprotocol.OperationInstall, packageName, command, args); err != nil {
		return fmt.Errorf("install package %s: %w", packageName, err)
	}
	return nil
}

func (HostPackageAdapter) BuilderRecipes(_ context.Context, capability string) ([]installerprotocol.BuilderRecipe, error) {
	recipes := installerprobe.BuilderRecipesFor(capability)
	if len(recipes) == 0 {
		return nil, fmt.Errorf("no trusted installation recipe for %s", capability)
	}
	return recipes, nil
}

func (a HostPackageAdapter) actions() installerprobe.Actions {
	lookPath := a.LookPath
	if lookPath == nil {
		lookPath = hostLoadLookPath
	}
	var runner installerprobe.CommandRunner
	if a.Run != nil {
		runner = packageActionCommandRunner{run: a.Run}
	}
	return installerprobe.NewActions(installerprobe.ActionConfig{LookPath: lookPath, Runner: runner})
}

var hostLoadDefinitions = map[string]hostLoadDefinition{
	"ffmpeg": {
		ID: "ffmpeg", Name: "FFmpeg", Package: "ffmpeg", Binary: "ffmpeg",
		Capabilities: []string{"display.recording.mp4", "display.recording.webm"},
		Platforms:    []string{"darwin", "linux", "windows"},
	},
}

var hostLoadLookPath = exec.LookPath

func inspectHostLoad(_ context.Context, id string, now time.Time) (HostLoad, error) {
	definition, ok := hostLoadDefinitions[strings.TrimSpace(id)]
	if !ok {
		return HostLoad{}, fmt.Errorf("host load %s was not found", id)
	}
	load := HostLoad{
		ID: definition.ID, Name: definition.Name, Package: definition.Package,
		Binary: definition.Binary, Capabilities: append([]string(nil), definition.Capabilities...),
		Permissions: append([]string(nil), definition.Permissions...), CheckedAt: now,
	}
	if !containsHostLoadString(definition.Platforms, runtime.GOOS) {
		load.Status = HostLoadUnsupported
		load.Message = fmt.Sprintf("host load is not supported on %s", runtime.GOOS)
		return load, nil
	}
	path, err := hostLoadLookPath(definition.Binary)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			load.Status = HostLoadPackageRequired
			load.Message = fmt.Sprintf("install package %s", definition.Package)
			return load, nil
		}
		return HostLoad{}, fmt.Errorf("check host load %s: %w", id, err)
	}
	load.Status = HostLoadReady
	load.Path = path
	load.Message = "host load is ready"
	return load, nil
}

// ObserveHostLoad routes host-load verification through the selected
// Installer Manager Package. The direct inspection path remains available
// only while the runtime is unconfigured.
func (s *Supervisor) ObserveHostLoad(ctx context.Context, id string, now time.Time) (HostLoad, error) {
	definition, ok := hostLoadDefinitions[strings.TrimSpace(id)]
	if !ok {
		return HostLoad{}, fmt.Errorf("host load %s was not found", id)
	}
	load := HostLoad{
		ID: definition.ID, Name: definition.Name, Package: definition.Package,
		Binary: definition.Binary, Capabilities: append([]string(nil), definition.Capabilities...),
		Permissions: append([]string(nil), definition.Permissions...), CheckedAt: now,
	}
	if !containsHostLoadString(definition.Platforms, runtime.GOOS) {
		load.Status = HostLoadUnsupported
		load.Message = fmt.Sprintf("host load is not supported on %s", runtime.GOOS)
		return load, nil
	}
	if s == nil {
		return inspectHostLoad(ctx, id, now)
	}
	s.reconcileMu.Lock()
	configuredAdapter := s.packageAdapter
	s.reconcileMu.Unlock()
	if s.allowInstallerFallback.Load() && isUnavailablePackageAdapter(configuredAdapter) {
		return inspectHostLoad(ctx, id, now)
	}
	adapter := s.packageAdapterSnapshot()
	installed, err := adapter.Verify(ctx, "", definition.Package, definition.Binary)
	if err != nil {
		return HostLoad{}, fmt.Errorf("verify host load %s: %w", id, err)
	}
	if !installed {
		load.Status = HostLoadPackageRequired
		load.Message = fmt.Sprintf("install package %s", definition.Package)
		return load, nil
	}
	load.Status = HostLoadReady
	load.Message = "host load is ready"
	return load, nil
}

type hostLoadTaskAdapter struct {
	Package    PackageAdapter
	Permission func(context.Context, string) (string, error)
}

var hostPermissionOpener = openHostPermissionSettings

func (h hostLoadTaskAdapter) Execute(ctx context.Context, task LoadTask) (LoadTaskResult, error) {
	adapter := h.Package
	if adapter == nil {
		// The native adapter is intentionally available only to direct, locally
		// constructed development task adapters. Composed runtime paths pass an
		// explicit PackageAdapter, including UnavailablePackageAdapter when the
		// Installer Manager Package is not selected.
		adapter = HostPackageAdapter{}
	}
	switch task.Action {
	case LoadTaskDetectBinary:
		if strings.TrimSpace(task.Binary) == "" {
			return LoadTaskResult{Status: LoadTaskFailed, Message: "binary is required"}, nil
		}
		installed, err := adapter.Verify(ctx, "", firstNonEmpty(task.Package, task.Binary), task.Binary)
		if err != nil {
			return LoadTaskResult{}, err
		}
		if !installed {
			return LoadTaskResult{Status: LoadTaskReady, Message: "binary is not installed"}, nil
		}
		return LoadTaskResult{Status: LoadTaskReady, Message: "binary is available"}, nil
	case LoadTaskInstallPackage:
		if task.Package == "" {
			return LoadTaskResult{Status: LoadTaskFailed, Message: "package is required"}, nil
		}
		adapter := h.Package
		if adapter == nil {
			adapter = HostPackageAdapter{}
		}
		installed, err := adapter.Verify(ctx, "", task.Package, task.Binary)
		if err != nil {
			return LoadTaskResult{}, err
		}
		if installed {
			return LoadTaskResult{Status: LoadTaskReady, Message: "package is already installed"}, nil
		}
		if task.Approval != "approved" {
			return LoadTaskResult{Status: LoadTaskApprovalRequired, Message: "package installation requires explicit approval"}, nil
		}
		if err := adapter.Install(ctx, "", PocketPackage{Name: task.Package, Binary: task.Binary}); err != nil {
			return LoadTaskResult{Status: LoadTaskFailed, Message: err.Error()}, nil
		}
		return LoadTaskResult{Status: LoadTaskReady, Message: "package installed"}, nil
	case LoadTaskRequestPermission:
		if task.Approval == "required" {
			return LoadTaskResult{Status: LoadTaskApprovalRequired, Message: "permission onboarding requires explicit approval"}, nil
		}
		openPermission := h.Permission
		if openPermission == nil {
			openPermission = hostPermissionOpener
		}
		target, err := openPermission(ctx, task.Permission)
		if err != nil {
			return LoadTaskResult{}, err
		}
		return LoadTaskResult{Status: LoadTaskPermissionRequired, Message: "permission onboarding opened" + target}, nil
	case LoadTaskVerify:
		if task.Capability == "display.recording" {
			installed, err := adapter.Verify(ctx, "", "ffmpeg", "ffmpeg")
			if err != nil {
				return LoadTaskResult{}, err
			}
			if !installed {
				return LoadTaskResult{Status: LoadTaskBlocked, Message: "install package ffmpeg"}, nil
			}
		}
		return LoadTaskResult{Status: LoadTaskReady, Message: "capability verified"}, nil
	default:
		return LoadTaskResult{Status: LoadTaskApprovalRequired, Message: fmt.Sprintf("task action %s requires a platform adapter", task.Action)}, nil
	}
}

func openHostPermissionSettings(ctx context.Context, permission string) (string, error) {
	result, err := permissionprobe.New(permissionprobe.Config{}).Open(ctx, permission)
	if err != nil {
		return "", err
	}
	if result.Message == "" {
		return "", nil
	}
	return " (" + result.Message + ")", nil
}

func containsHostLoadString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (s *Server) handleHostLoads(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	suffix := strings.TrimPrefix(r.URL.Path, "/api/host-loads")
	if suffix != "" && suffix != "/" && !strings.HasPrefix(suffix, "/") {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(strings.Trim(suffix, "/"), "/")
	if len(parts) > 1 {
		http.NotFound(w, r)
		return
	}
	now := time.Now().UTC()
	if parts[0] != "" {
		load, err := s.supervisor.ObserveHostLoad(r.Context(), parts[0], now)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, load, 200)
		return
	}
	loads := make([]HostLoad, 0, len(hostLoadDefinitions))
	for id := range hostLoadDefinitions {
		load, err := s.supervisor.ObserveHostLoad(r.Context(), id, now)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		loads = append(loads, load)
	}
	writeJSON(w, loads, http.StatusOK)
}
