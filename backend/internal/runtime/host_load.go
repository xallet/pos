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

type hostLoadTaskAdapter struct{}

var hostPermissionOpener = openHostPermissionSettings

func (hostLoadTaskAdapter) Execute(ctx context.Context, task LoadTask) (LoadTaskResult, error) {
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
		if binary := task.Binary; binary != "" {
			if _, err := hostLoadLookPath(binary); err == nil {
				return LoadTaskResult{Status: LoadTaskReady, Message: "package is already installed"}, nil
			}
		}
		return LoadTaskResult{Status: LoadTaskApprovalRequired, Message: "package installation requires explicit approval"}, nil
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
