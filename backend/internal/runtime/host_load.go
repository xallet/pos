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

type packageCommandRunner func(context.Context, string, []string) ([]byte, error)

// HostPackageAdapter maps a Manager package declaration to the host package
// manager. Native managers preserve package names as command arguments. The
// shell manager instead executes the declaration's explicit command recipe.
type HostPackageAdapter struct {
	LookPath packageLookPath
	Run      packageCommandRunner
}

type packageLookPath func(string) (string, error)

func (a HostPackageAdapter) Verify(_ context.Context, _ string, packageName, binary string) (bool, error) {
	binary = strings.TrimSpace(binary)
	if binary == "" {
		binary = strings.TrimSpace(packageName)
	}
	if binary == "" {
		return false, fmt.Errorf("package verification requires a binary")
	}
	lookPath := a.LookPath
	if lookPath == nil {
		lookPath = hostLoadLookPath
	}
	path, err := lookPath(binary)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return strings.TrimSpace(path) != "", nil
}

func (a HostPackageAdapter) Install(ctx context.Context, managerID string, pkg PocketPackage) error {
	packageName := strings.TrimSpace(pkg.Name)
	if packageName == "" {
		return fmt.Errorf("package name is required")
	}
	command, args, err := a.installCommand(managerID, pkg)
	if err != nil {
		return err
	}
	run := a.Run
	if run == nil {
		run = func(ctx context.Context, command string, args []string) ([]byte, error) {
			return exec.CommandContext(ctx, command, args...).CombinedOutput()
		}
	}
	output, err := run(ctx, command, args)
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message != "" {
			return fmt.Errorf("install package %s: %s: %w", packageName, message, err)
		}
		return fmt.Errorf("install package %s: %w", packageName, err)
	}
	return nil
}

func (a HostPackageAdapter) installCommand(managerID string, pkg PocketPackage) (string, []string, error) {
	packageName := strings.TrimSpace(pkg.Name)
	lookPath := a.LookPath
	if lookPath == nil {
		lookPath = hostLoadLookPath
	}
	manager := func(candidate string) bool {
		_, err := lookPath(candidate)
		return err == nil
	}
	managerID = strings.ToLower(strings.TrimSpace(managerID))
	if managerID == "shell" {
		if pkg.Install == nil || strings.TrimSpace(pkg.Install.Command) == "" {
			return "", nil, fmt.Errorf("shell manager requires an install command for package %s", packageName)
		}
		return pkg.Install.Command, append([]string(nil), pkg.Install.Args...), nil
	}
	if managerID == "" || managerID == "host" {
		switch runtime.GOOS {
		case "darwin":
			managerID = "homebrew"
		case "linux":
			if manager("apt-get") {
				managerID = "apt"
			} else if manager("dnf") {
				managerID = "dnf"
			} else if manager("pacman") {
				managerID = "pacman"
			}
		case "windows":
			managerID = "winget"
		}
	}
	switch managerID {
	case "homebrew", "brew":
		if !manager("brew") {
			return "", nil, fmt.Errorf("Homebrew is required to install package %s", packageName)
		}
		return "brew", []string{"install", packageName}, nil
	case "apt", "apt-get":
		if !manager("apt-get") {
			return "", nil, fmt.Errorf("apt-get is required to install package %s", packageName)
		}
		return "sudo", []string{"apt-get", "install", "-y", packageName}, nil
	case "dnf":
		if !manager("dnf") {
			return "", nil, fmt.Errorf("dnf is required to install package %s", packageName)
		}
		return "sudo", []string{"dnf", "install", "-y", packageName}, nil
	case "pacman":
		if !manager("pacman") {
			return "", nil, fmt.Errorf("pacman is required to install package %s", packageName)
		}
		return "sudo", []string{"pacman", "-S", "--noconfirm", packageName}, nil
	case "winget":
		if !manager("winget") {
			return "", nil, fmt.Errorf("winget is required to install package %s", packageName)
		}
		return "winget", []string{"install", "--id", packageName, "--exact", "--accept-source-agreements", "--accept-package-agreements"}, nil
	}
	return "", nil, fmt.Errorf("package manager %q is unavailable on %s", managerID, runtime.GOOS)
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

type hostLoadTaskAdapter struct {
	Package PackageAdapter
}

var hostPermissionOpener = openHostPermissionSettings

func (h hostLoadTaskAdapter) Execute(ctx context.Context, task LoadTask) (LoadTaskResult, error) {
	switch task.Action {
	case LoadTaskDetectBinary:
		if strings.TrimSpace(task.Binary) == "" {
			return LoadTaskResult{Status: LoadTaskFailed, Message: "binary is required"}, nil
		}
		if _, err := hostLoadLookPath(task.Binary); err != nil {
			if err == exec.ErrNotFound {
				return LoadTaskResult{Status: LoadTaskReady, Message: "binary is not installed"}, nil
			}
			return LoadTaskResult{}, err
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
		target, err := hostPermissionOpener(ctx, task.Permission)
		if err != nil {
			return LoadTaskResult{}, err
		}
		return LoadTaskResult{Status: LoadTaskPermissionRequired, Message: "permission onboarding opened" + target}, nil
	case LoadTaskVerify:
		if task.Capability == "display.recording" {
			load, err := inspectHostLoad(ctx, "ffmpeg", time.Now().UTC())
			if err != nil {
				return LoadTaskResult{}, err
			}
			if load.Status != HostLoadReady {
				return LoadTaskResult{Status: LoadTaskBlocked, Message: load.Message}, nil
			}
		}
		return LoadTaskResult{Status: LoadTaskReady, Message: "capability verified"}, nil
	default:
		return LoadTaskResult{Status: LoadTaskApprovalRequired, Message: fmt.Sprintf("task action %s requires a platform adapter", task.Action)}, nil
	}
}

func openHostPermissionSettings(ctx context.Context, permission string) (string, error) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if permission != "macos.screen-recording" {
			return "", fmt.Errorf("unsupported macOS permission %s", permission)
		}
		command = exec.CommandContext(ctx, "open", "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture")
	case "windows":
		if permission != "windows.screen-capture" {
			return "", fmt.Errorf("unsupported Windows permission %s", permission)
		}
		command = exec.CommandContext(ctx, "cmd", "/c", "start", "ms-settings:privacy")
	case "linux":
		switch permission {
		case "linux.pipewire-portal":
			command = exec.CommandContext(ctx, "xdg-open", "settings://privacy")
		case "linux.x11":
			return " (X11 does not require a separate settings flow)", nil
		default:
			return "", fmt.Errorf("unsupported Linux permission %s", permission)
		}
	default:
		return "", fmt.Errorf("permission onboarding is unsupported on %s", runtime.GOOS)
	}
	if err := command.Start(); err != nil {
		return "", fmt.Errorf("open permission settings: %w", err)
	}
	return " (follow the operating system prompt)", nil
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
		load, err := inspectHostLoad(r.Context(), parts[0], now)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, load, 200)
		return
	}
	loads := make([]HostLoad, 0, len(hostLoadDefinitions))
	for id := range hostLoadDefinitions {
		load, err := inspectHostLoad(r.Context(), id, now)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		loads = append(loads, load)
	}
	writeJSON(w, loads, http.StatusOK)
}
