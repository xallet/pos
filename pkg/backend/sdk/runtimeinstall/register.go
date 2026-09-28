package runtimeinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Registration struct {
	Publication
	Registered bool `json:"registered"`
}

// RegisterOptions controls explicit replacement of the old development
// macOS LaunchAgent. Replacement is never inferred from an install request.
type RegisterOptions struct {
	ReplaceLegacy bool
}

// Register publishes and registers a per-user service. Registration does not
// imply daemon readiness. Unsupported native platforms fail before writes.
func Register(ctx context.Context, c Config, directory string) (Registration, error) {
	return RegisterWithOptions(ctx, c, directory, RegisterOptions{})
}

// RegisterWithOptions registers a per-user service and optionally removes the
// old development LaunchAgent when the caller explicitly requests it.
func RegisterWithOptions(ctx context.Context, c Config, directory string, options RegisterOptions) (Registration, error) {
	platform := normalizePlatform(c.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform != runtime.GOOS {
		return Registration{}, errors.New("native registration requires the current platform")
	}
	result, err := register(ctx, c, directory, platform, os.Getuid(), func(ctx context.Context, binary string, args ...string) ([]byte, error) {
		if binary == "powershell.exe" {
			var err error
			binary, err = nativePowerShellPath()
			if err != nil {
				return nil, err
			}
		}
		command := exec.CommandContext(ctx, binary, args...)
		output := &serviceCommandOutput{}
		command.Stdout, command.Stderr = output, output
		err := command.Run()
		return output.data, err
	})
	if err != nil {
		return result, err
	}
	if platform == "darwin" && options.ReplaceLegacy {
		home, err := currentHome("darwin")
		if err != nil {
			return result, fmt.Errorf("service registered but legacy cleanup could not resolve the home directory: %w", err)
		}
		if err := cleanupLegacy(ctx, filepath.Join(home, "Library", "LaunchAgents"), defaultCommandRunner); err != nil {
			return result, fmt.Errorf("service registered but legacy cleanup failed: %w", err)
		}
	}
	return result, nil
}

type serviceCommandOutput struct{ data []byte }

func (b *serviceCommandOutput) Write(value []byte) (int, error) {
	if len(b.data)+len(value) > 64*1024 {
		return 0, errors.New("service manager output exceeds limit")
	}
	b.data = append(b.data, value...)
	return len(value), nil
}

func register(ctx context.Context, c Config, directory, platform string, uid int, run func(context.Context, string, ...string) ([]byte, error)) (Registration, error) {
	if ctx == nil {
		return Registration{}, errors.New("registration requires a context")
	}
	if err := ctx.Err(); err != nil {
		return Registration{}, err
	}
	if (platform != "darwin" && platform != "linux" && platform != "windows") || c.Platform != platform || (platform != "windows" && uid <= 0) {
		return Registration{}, errors.New("native registration requires the current platform and a non-root user")
	}
	definition, err := Render(c)
	if err != nil {
		return Registration{}, err
	}
	var windowsCommand string
	if platform == "windows" {
		windowsCommand, err = windowsRegistrationCommand(c.UserID, definition.Content)
		if err != nil {
			return Registration{}, err
		}
	}
	info, err := os.Stat(c.Executable)
	if err != nil || !info.Mode().IsRegular() || (platform != "windows" && info.Mode().Perm()&0111 == 0) {
		return Registration{}, errors.New("daemon executable is unavailable or not executable")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if platform == "linux" {
		output, queryErr := run(ctx, "/usr/bin/systemctl", "--user", "show", "xalletd.service", "--property=LoadState", "--property=FragmentPath")
		if ctx.Err() != nil {
			return Registration{}, ctx.Err()
		}
		// Missing units may produce a nonzero exit status; accept only the
		// explicit property pair, never an arbitrary command failure.
		properties := map[string]string{}
		for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				return Registration{}, errors.New("cannot establish user service registration state")
			}
			if _, duplicate := properties[key]; duplicate {
				return Registration{}, errors.New("ambiguous user service registration state")
			}
			properties[key] = value
		}
		_, hasFragment := properties["FragmentPath"]
		if len(properties) != 2 || !hasFragment || properties["LoadState"] != "not-found" || properties["FragmentPath"] != "" {
			return Registration{}, errors.New("user service already exists or its registration state is unavailable")
		}
		if queryErr != nil {
			var exit *exec.ExitError
			if !errors.As(queryErr, &exit) || exit.ExitCode() != 4 {
				return Registration{}, errors.New("cannot query user service manager")
			}
		}
	}
	publication, err := Publish(c, directory)
	result := Registration{Publication: publication}
	if err != nil {
		return result, err
	}
	if platform == "linux" {
		_, err = run(ctx, "/usr/bin/systemctl", "--user", "enable", "--now", publication.Path)
	} else if platform == "windows" {
		_, err = run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", windowsCommand)
	} else {
		_, err = run(ctx, "/bin/launchctl", "bootstrap", "gui/"+strconv.Itoa(uid), publication.Path)
	}
	if err != nil {
		return result, errors.New("service definition was prepared but registration failed; check the user service manager for an existing service or startup error")
	}
	result.Registered = true
	return result, nil
}
