package runtimeinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ServiceStatus is the backend-owned service projection. It does not infer
// readiness from the service manager alone; daemonReady is checked separately
// through the authenticated product endpoint's public health identity.
type ServiceStatus struct {
	ServiceDefinition string `json:"serviceDefinition"`
	Service           string `json:"service"`
	Installed         bool   `json:"installed"`
	Active            bool   `json:"active"`
	DaemonReady       bool   `json:"daemonReady"`
	Message           string `json:"message"`
}

type commandRunner func(context.Context, string, ...string) ([]byte, error)

func defaultCommandRunner(ctx context.Context, binary string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, binary, args...)
	return command.Output()
}

func serviceDirectoryPath(c Config, directory string) (string, string, error) {
	platform := normalizePlatform(c.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform != "darwin" && platform != "linux" && platform != "windows" {
		return "", "", errors.New("unsupported service platform")
	}
	if !filepath.IsAbs(directory) || !validText(directory) {
		return "", "", errors.New("service directory must be an absolute valid path")
	}
	definition := "xalletd.service"
	service := "xalletd.service"
	if platform == "darwin" {
		definition, service = "com.xallet.plist", "com.xallet"
	}
	if platform == "windows" {
		definition, service = "Xallet Runtime.xml", "Xallet Runtime"
	}
	return filepath.Join(filepath.Clean(directory), definition), service, nil
}

func validateServiceConfig(c Config) (string, error) {
	platform := normalizePlatform(c.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform != runtime.GOOS {
		return "", errors.New("service lifecycle must target the current operating system")
	}
	if strings.TrimSpace(c.DataRoot) == "" {
		return "", errors.New("service lifecycle requires the backend data root")
	}
	if c.Port == 0 {
		c.Port = 8090
	}
	if c.Port < 1024 || c.Port > 65535 {
		return "", errors.New("service port must be between 1024 and 65535")
	}
	return platform, nil
}

// Status reports service registration and daemon readiness without starting
// anything. The definition path is supplied by backend installation tooling.
func Status(ctx context.Context, c Config, directory string) (ServiceStatus, error) {
	return status(ctx, c, directory, defaultCommandRunner)
}

func status(ctx context.Context, c Config, directory string, run commandRunner) (ServiceStatus, error) {
	platform, err := validateServiceConfig(c)
	if err != nil {
		return ServiceStatus{}, err
	}
	definition, service, err := serviceDirectoryPath(c, directory)
	if err != nil {
		return ServiceStatus{}, err
	}
	info, statErr := os.Lstat(definition)
	installed := statErr == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0
	active := false
	managerState := "service definition is not installed"
	if platform == "darwin" {
		output, callErr := run(ctx, "/bin/launchctl", "print", launchAgentDomain()+"/"+service)
		active = callErr == nil
		if active {
			managerState = strings.TrimSpace(string(output))
		} else if installed {
			managerState = "service definition is installed but inactive"
		}
	} else if platform == "linux" {
		output, callErr := run(ctx, "/usr/bin/systemctl", "--user", "show", service, "--property=LoadState", "--property=ActiveState")
		state := parseProperties(output)
		active = state["ActiveState"] == "active"
		if callErr == nil || len(state) > 0 {
			managerState = fmt.Sprintf("load=%s active=%s", state["LoadState"], state["ActiveState"])
		} else if installed {
			managerState = "service definition is installed but inactive"
		}
	} else {
		output, callErr := run(ctx, "schtasks.exe", "/Query", "/TN", service, "/FO", "LIST")
		text := strings.ToLower(string(output))
		active = callErr == nil && strings.Contains(text, "running")
		if callErr == nil {
			managerState = strings.TrimSpace(string(output))
		} else if installed {
			managerState = "service definition is installed but inactive"
		}
	}
	ready := daemonReady(c.Port)
	message := managerState
	if ready {
		message += "; xalletd is ready"
	} else {
		message += "; xalletd is not ready"
	}
	return ServiceStatus{ServiceDefinition: definition, Service: service, Installed: installed, Active: active, DaemonReady: ready, Message: message}, nil
}

func parseProperties(output []byte) map[string]string {
	properties := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			properties[key] = value
		}
	}
	return properties
}

func daemonReady(port int) bool {
	if port == 0 {
		port = 8090
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/healthz", nil)
	if err != nil {
		return false
	}
	response, err := (&http.Client{Timeout: 1500 * time.Millisecond}).Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var value struct {
		OK       bool   `json:"ok"`
		Service  string `json:"service"`
		Protocol string `json:"protocol"`
	}
	if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
		return false
	}
	return value.OK && value.Service == "xalletd" && value.Protocol == "xallet.runtime/v1"
}

// Start asks the OS supervisor to start the registered backend. It does not
// spawn xalletd directly.
func Start(ctx context.Context, c Config) error {
	platform, err := validateServiceConfig(c)
	if err != nil {
		return err
	}
	return serviceAction(ctx, platform, "start", defaultCommandRunner)
}

// Stop asks the OS supervisor to stop xalletd while retaining registration.
func Stop(ctx context.Context, c Config) error {
	platform, err := validateServiceConfig(c)
	if err != nil {
		return err
	}
	return serviceAction(ctx, platform, "stop", defaultCommandRunner)
}

func serviceAction(ctx context.Context, platform, action string, run commandRunner) error {
	var binary string
	var args []string
	switch platform {
	case "darwin":
		domain := launchAgentDomain()
		if action == "start" {
			binary, args = "/bin/launchctl", []string{"kickstart", "-k", domain + "/com.xallet"}
		} else {
			binary, args = "/bin/launchctl", []string{"kill", "SIGTERM", domain + "/com.xallet"}
		}
	case "linux":
		binary, args = "/usr/bin/systemctl", []string{"--user", action, "xalletd.service"}
	default:
		if action == "start" {
			binary, args = "schtasks.exe", []string{"/Run", "/TN", "Xallet Runtime"}
		} else {
			binary, args = "schtasks.exe", []string{"/End", "/TN", "Xallet Runtime"}
		}
	}
	if _, err := run(ctx, binary, args...); err != nil {
		return fmt.Errorf("service %s failed: %w", action, err)
	}
	return nil
}

// RemoveService unregisters the current backend service and removes only its
// definition file. It leaves the backend installation and durable state for
// explicit uninstall handling.
func RemoveService(ctx context.Context, c Config) error {
	platform, err := validateServiceConfig(c)
	if err != nil {
		return err
	}
	home, err := currentHome(platform)
	if err != nil {
		return err
	}
	definitionDir := defaultServiceDirectory(platform, home, c.Root)
	return removeServiceAt(ctx, c, definitionDir, platform, defaultCommandRunner)
}

// RemoveServiceAt unregisters the current backend service from an explicit
// service-definition directory. It is used by the installer and is safe for
// custom per-user service directories.
func RemoveServiceAt(ctx context.Context, c Config, directory string) error {
	platform, err := validateServiceConfig(c)
	if err != nil {
		return err
	}
	return removeServiceAt(ctx, c, directory, platform, defaultCommandRunner)
}

func removeServiceAt(ctx context.Context, c Config, directory, platform string, run commandRunner) error {
	definition, service, err := serviceDirectoryPath(c, directory)
	if err != nil {
		return err
	}
	var binary string
	var args []string
	switch platform {
	case "darwin":
		binary, args = "/bin/launchctl", []string{"bootout", launchAgentDomain() + "/" + service}
	case "linux":
		binary, args = "/usr/bin/systemctl", []string{"--user", "disable", "--now", service}
	default:
		binary, args = "schtasks.exe", []string{"/Delete", "/TN", service, "/F"}
	}
	if _, managerErr := run(ctx, binary, args...); managerErr != nil && fileExists(definition) {
		return fmt.Errorf("remove backend service: %w", managerErr)
	}
	if info, statErr := os.Lstat(definition); statErr == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("refusing to remove a non-regular service definition")
		}
		if err := os.Remove(definition); err != nil {
			return fmt.Errorf("remove backend service definition: %w", err)
		}
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// CleanupLegacy removes only the development LaunchAgent named
// com.xallet.runtime. It is never called implicitly by registration.
func CleanupLegacy(ctx context.Context) error {
	if runtime.GOOS != "darwin" {
		return errors.New("legacy Xallet service cleanup is only defined for macOS")
	}
	path, err := currentHome("darwin")
	if err != nil {
		return err
	}
	return cleanupLegacy(ctx, filepath.Join(path, "Library", "LaunchAgents"), defaultCommandRunner)
}

func cleanupLegacy(ctx context.Context, directory string, run commandRunner) error {
	legacy := "com.xallet.runtime"
	_, printErr := run(ctx, "/bin/launchctl", "print", launchAgentDomain()+"/"+legacy)
	if printErr == nil {
		if _, err := run(ctx, "/bin/launchctl", "bootout", launchAgentDomain()+"/"+legacy); err != nil {
			return fmt.Errorf("remove legacy Xallet service: %w", err)
		}
	}
	definition := filepath.Join(directory, legacy+".plist")
	if info, err := os.Lstat(definition); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("refusing to remove a non-regular legacy service definition")
		}
		if err := os.Remove(definition); err != nil {
			return fmt.Errorf("remove legacy service definition: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func launchAgentDomain() string {
	return "gui/" + strconv.Itoa(os.Getuid())
}
