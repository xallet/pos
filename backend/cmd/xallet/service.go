package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"

	"github.com/akive/xallet/backend/sdk/runtimeinstall"
)

var backendServiceOptions = map[string]bool{
	"--platform": true, "--artifact-dir": true, "--registry-dir": true,
	"--packages-dir": true, "--install-root": true, "--data-root": true,
	"--migrator-dir": true,
	"--ipc-root":     true, "--directory": true, "--port": true,
	"--key-provider": true, "--user-id": true, "--version": true,
}

var lifecycleServiceOptions = map[string]bool{
	"--platform": true, "--install-root": true, "--data-root": true,
	"--ipc-root": true, "--directory": true, "--port": true,
	"--key-provider": true, "--user-id": true,
}

var legacyServiceOptions = map[string]bool{
	"--platform": true, "--executable": true, "--root": true,
	"--data-root": true, "--ipc-root": true, "--directory": true,
	"--port": true, "--key-provider": true, "--user-id": true,
}

func commandService(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writeServiceUsage(stdout)
		return nil
	}
	command := args[0]
	switch command {
	case "render":
		return commandServiceRender(args[1:], stdout)
	case "prepare", "register":
		return commandServiceDefinition(ctx, command, args[1:], stdout)
	case "install", "upgrade":
		return commandServiceInstallation(ctx, command, args[1:], stdout)
	case "status", "start", "stop", "uninstall":
		return commandServiceLifecycle(ctx, command, args[1:], stdout)
	case "cleanup-legacy":
		if len(args) != 1 {
			return errors.New("usage: xallet service cleanup-legacy")
		}
		if err := runtimeinstall.CleanupLegacy(ctx); err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{"cleaned": true, "service": "com.xallet.runtime"})
	default:
		return errors.New("service supports render, prepare, register, install, upgrade, status, start, stop, uninstall, and cleanup-legacy")
	}
}

func commandServiceRender(args []string, stdout io.Writer) error {
	allowed := map[string]bool{
		"--platform": true, "--executable": true, "--root": true,
		"--data-root": true, "--ipc-root": true, "--port": true,
		"--key-provider": true, "--user-id": true,
	}
	options, err := parseNamedOptions(args, allowed)
	if err != nil {
		return err
	}
	config, err := legacyServiceConfig(options)
	if err != nil {
		return err
	}
	definition, err := runtimeinstall.Render(config)
	if err != nil {
		return err
	}
	value, err := json.Marshal(definition)
	if err != nil {
		return err
	}
	return writeRawJSON(stdout, value)
}

func commandServiceDefinition(ctx context.Context, command string, args []string, stdout io.Writer) error {
	options, replaceLegacy, err := parseServiceOptions(args, command == "register", legacyServiceOptions)
	if err != nil {
		return err
	}
	if options["--directory"] == "" {
		return fmt.Errorf("service %s requires --directory with an existing absolute directory", command)
	}
	config, err := legacyServiceConfig(options)
	if err != nil {
		return err
	}
	if command == "register" {
		result, err := runtimeinstall.RegisterWithOptions(ctx, config, options["--directory"], runtimeinstall.RegisterOptions{ReplaceLegacy: replaceLegacy})
		if err != nil {
			return err
		}
		return writeJSON(stdout, result)
	}
	publication, err := runtimeinstall.Publish(config, options["--directory"])
	if err != nil {
		return err
	}
	return writeJSON(stdout, publication)
}

func commandServiceInstallation(ctx context.Context, command string, args []string, stdout io.Writer) error {
	options, replaceLegacy, err := parseServiceOptions(args, true, backendServiceOptions)
	if err != nil {
		return err
	}
	config, err := backendConfigFromOptions(options, replaceLegacy)
	if err != nil {
		return err
	}
	for name, label := range map[string]string{
		"--artifact-dir": "artifact",
		"--registry-dir": "registry",
		"--packages-dir": "Package driver",
		"--migrator-dir": "database migration Worker",
	} {
		if strings.TrimSpace(options[name]) == "" {
			return fmt.Errorf("service %s requires %s source directory", command, label)
		}
	}
	var result runtimeinstall.BackendInstallResult
	if command == "install" {
		result, err = runtimeinstall.Install(ctx, config)
	} else {
		result, err = runtimeinstall.Upgrade(ctx, config)
	}
	if err != nil {
		return err
	}
	return writeJSON(stdout, result)
}

func commandServiceLifecycle(ctx context.Context, command string, args []string, stdout io.Writer) error {
	options, _, err := parseServiceOptions(args, false, lifecycleServiceOptions)
	if err != nil {
		return err
	}
	config, err := backendConfigFromOptions(options, false)
	if err != nil {
		return err
	}
	serviceConfig, err := config.ServiceConfig()
	if err != nil {
		return err
	}
	switch command {
	case "status":
		status, err := runtimeinstall.Status(ctx, serviceConfig, config.ServiceDir)
		if err != nil {
			return err
		}
		return writeJSON(stdout, status)
	case "start", "stop":
		if command == "start" {
			err = runtimeinstall.Start(ctx, serviceConfig)
		} else {
			err = runtimeinstall.Stop(ctx, serviceConfig)
		}
		if err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{"action": command, "service": runtimeinstall.ServiceName(config.Platform), "requested": true})
	case "uninstall":
		result, err := runtimeinstall.Uninstall(ctx, config)
		if err != nil {
			return err
		}
		return writeJSON(stdout, result)
	default:
		return fmt.Errorf("unsupported service lifecycle command %q", command)
	}
}

func parseServiceOptions(args []string, allowReplaceLegacy bool, allowed map[string]bool) (map[string]string, bool, error) {
	filtered := make([]string, 0, len(args))
	replaceLegacy := false
	for len(args) > 0 {
		if args[0] != "--replace-legacy" {
			filtered = append(filtered, args[0])
			args = args[1:]
			continue
		}
		if !allowReplaceLegacy {
			return nil, false, errors.New("--replace-legacy is only allowed for service register and install/upgrade")
		}
		if replaceLegacy {
			return nil, false, errors.New("--replace-legacy can only be given once")
		}
		replaceLegacy = true
		args = args[1:]
	}
	options, err := parseNamedOptions(filtered, allowed)
	return options, replaceLegacy, err
}

func legacyServiceConfig(options map[string]string) (runtimeinstall.Config, error) {
	platform := strings.TrimSpace(options["--platform"])
	if platform == "" {
		platform = runtime.GOOS
	}
	port, err := servicePort(options["--port"])
	if err != nil {
		return runtimeinstall.Config{}, err
	}
	return runtimeinstall.Config{
		Platform: platform, Executable: options["--executable"], Root: options["--root"],
		DataRoot: options["--data-root"], IPCRoot: options["--ipc-root"], Port: port,
		KeyProvider: options["--key-provider"], UserID: options["--user-id"],
	}, nil
}

func backendConfigFromOptions(options map[string]string, replaceLegacy bool) (runtimeinstall.BackendConfig, error) {
	platform := strings.TrimSpace(options["--platform"])
	if platform == "" {
		platform = runtime.GOOS
	}
	config, err := runtimeinstall.DefaultBackendConfig(platform)
	if err != nil {
		return runtimeinstall.BackendConfig{}, err
	}
	config.ArtifactDir = options["--artifact-dir"]
	config.RegistryDir = options["--registry-dir"]
	config.PackagesDir = options["--packages-dir"]
	config.MigratorDir = options["--migrator-dir"]
	if value := options["--install-root"]; value != "" {
		config.InstallRoot = value
	}
	if value := options["--data-root"]; value != "" {
		config.DataRoot = value
	}
	if value := options["--ipc-root"]; value != "" {
		config.IPCRoot = value
	}
	if value := options["--directory"]; value != "" {
		config.ServiceDir = value
	}
	if value := options["--key-provider"]; value != "" {
		config.KeyProvider = value
	}
	if value := options["--user-id"]; value != "" {
		config.UserID = value
	}
	if value := options["--version"]; value != "" {
		config.Version = value
	}
	config.Port, err = servicePort(options["--port"])
	if err != nil {
		return runtimeinstall.BackendConfig{}, err
	}
	config.ReplaceLegacy = replaceLegacy
	return config, nil
}

func servicePort(value string) (int, error) {
	if strings.TrimSpace(value) == "" {
		return 8090, nil
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1024 || port > 65535 {
		return 0, errors.New("service port must be between 1024 and 65535")
	}
	return port, nil
}

func writeServiceUsage(writer io.Writer) {
	fmt.Fprint(writer, `Usage:
  xallet service install --artifact-dir ABSOLUTE_DIRECTORY
                         --registry-dir ABSOLUTE_DIRECTORY
                         --packages-dir ABSOLUTE_DIRECTORY
                         --migrator-dir ABSOLUTE_DIRECTORY
                         [--install-root ABSOLUTE_PATH]
                         [--data-root ABSOLUTE_PATH] [--ipc-root ABSOLUTE_PATH]
                         [--directory ABSOLUTE_DIRECTORY] [--version VERSION]
                         [--platform darwin|linux|windows] [--port 8090]
                         [--key-provider platform|file] [--user-id WINDOWS_USER]
                         [--replace-legacy]
  xallet service upgrade [the same options as install]
  xallet service status [--platform darwin|linux|windows]
                        [--install-root ABSOLUTE_PATH]
                        [--data-root ABSOLUTE_PATH] [--ipc-root ABSOLUTE_PATH]
                        [--directory ABSOLUTE_DIRECTORY] [--port 8090]
  xallet service start|stop [the same lifecycle options]
  xallet service uninstall [the same lifecycle options]
  xallet service cleanup-legacy

  xallet service render --executable ABSOLUTE_PATH --root ABSOLUTE_PATH
                        --data-root ABSOLUTE_PATH [--ipc-root ABSOLUTE_PATH]
                        [--platform darwin|linux|windows] [--port 8090]
                        [--key-provider platform|file] [--user-id WINDOWS_USER]
  xallet service prepare [the same render options] --directory ABSOLUTE_DIRECTORY
  xallet service register [the same render options] --directory ABSOLUTE_DIRECTORY
                        [--replace-legacy]

Install copies xalletd, registry files, and reusable Package drivers into a
backend-owned layout before registering the OS service. Upgrade replaces only
those backend artifacts and preserves durable state. Uninstall removes the
backend installation and service definition but preserves durable state.
`)
}
