package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"

	"github.com/akive/xallet/backend/sdk/runtimeinstall"
)

func commandService(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writeServiceUsage(stdout)
		return nil
	}
	if args[0] != "render" && args[0] != "prepare" && args[0] != "register" {
		return errors.New("service supports render, prepare, and register")
	}
	allowed := map[string]bool{"--platform": true, "--executable": true, "--root": true, "--data-root": true, "--ipc-root": true, "--port": true, "--key-provider": true, "--user-id": true}
	if args[0] != "render" {
		allowed["--directory"] = true
	}
	options, err := parseNamedOptions(args[1:], allowed)
	if err != nil {
		return err
	}
	platform := options["--platform"]
	if platform == "" {
		platform = runtime.GOOS
	}
	port := 8090
	if value := options["--port"]; value != "" {
		port, err = strconv.Atoi(value)
		if err != nil || port < 1024 || port > 65535 {
			return errors.New("service port must be between 1024 and 65535")
		}
	}
	config := runtimeinstall.Config{Platform: platform, Executable: options["--executable"], Root: options["--root"], DataRoot: options["--data-root"], IPCRoot: options["--ipc-root"], Port: port, KeyProvider: options["--key-provider"], UserID: options["--user-id"]}
	if args[0] != "render" {
		if options["--directory"] == "" {
			return errors.New("service prepare/register requires --directory with an existing absolute directory")
		}
		if args[0] == "register" {
			result, err := runtimeinstall.Register(ctx, config, options["--directory"])
			if err != nil {
				return err
			}
			value, err := json.Marshal(result)
			if err != nil {
				return err
			}
			return writeRawJSON(stdout, value)
		}
		publication, err := runtimeinstall.Publish(config, options["--directory"])
		if err != nil {
			return err
		}
		value, err := json.Marshal(publication)
		if err != nil {
			return err
		}
		return writeRawJSON(stdout, value)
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

func writeServiceUsage(writer io.Writer) {
	fmt.Fprint(writer, `Usage:
  xallet service render --executable ABSOLUTE_PATH --root ABSOLUTE_PATH
                        --data-root ABSOLUTE_PATH [--ipc-root ABSOLUTE_PATH]
                        [--platform darwin|linux|windows] [--port 8090]
                        [--key-provider platform|file] [--user-id WINDOWS_USER]
  xallet service prepare [the same options] --directory ABSOLUTE_DIRECTORY
  xallet service register [the same options] --directory ABSOLUTE_DIRECTORY

Render prints the filename and content without writing. Prepare writes a complete
definition into an existing directory, reuses identical files, and refuses to
replace other content. Neither command connects to xalletd, registers a service,
or launches a process. Windows requires an explicit user ID and local drive paths.
Register supports non-root macOS and Linux users and can start xalletd. It never
unloads or replaces a registered service. Linux requires an explicitly missing
unit before enable --now. Windows creates a least-privilege logon task from a
non-elevated session; --user-id must match the current account name or SID.
Windows registration does not start the task immediately. Registration success
is not daemon readiness on any platform.
`)
}
