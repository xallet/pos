package installerprobe

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	goruntime "runtime"
	"sort"
	"strings"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
)

// ActionConfig configures native package verification and lifecycle actions.
// It is intentionally independent of xalletd's Pocket and adapter types so a
// standalone Manager Package and a development fallback can share the same
// provider mechanics.
type ActionConfig struct {
	LookPath func(string) (string, error)
	Runner   CommandRunner
}

// Actions is the native installer Manager action boundary.
type Actions struct {
	lookPath func(string) (string, error)
	runner   CommandRunner
}

func NewActions(config ActionConfig) Actions {
	lookPath := config.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	runner := config.Runner
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	return Actions{lookPath: lookPath, runner: runner}
}

func (a Actions) Verify(_ context.Context, packageName, binary string) (bool, error) {
	binary = strings.TrimSpace(binary)
	if binary == "" {
		binary = strings.TrimSpace(packageName)
	}
	if binary == "" {
		return false, errors.New("package or binary is required")
	}
	path, err := a.lookPath(binary)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return strings.TrimSpace(path) != "", nil
}

// Change executes an approved native installer action. Native output is
// discarded at this boundary; callers receive only an error summary.
func (a Actions) Change(ctx context.Context, manager string, operation installerprotocol.Operation, packageName, explicitCommand string, explicitArgs []string) error {
	packageName = strings.TrimSpace(packageName)
	if packageName == "" {
		return errors.New("package is required")
	}
	manager = a.resolveManager(manager)
	command, args, err := a.commandFor(manager, operation, packageName, explicitCommand, explicitArgs)
	if err != nil {
		return err
	}
	if _, err := a.runner.Run(ctx, command, args...); err != nil {
		return err
	}
	return nil
}

func (a Actions) List(ctx context.Context, manager string) ([]installerprotocol.Installation, error) {
	manager = a.resolveManager(manager)
	command, args, format, err := listCommand(manager)
	if err != nil {
		return nil, err
	}
	if _, err := a.lookPath(command); err != nil {
		if manager != "pip" {
			return nil, err
		}
		command = "pip"
		if _, err := a.lookPath(command); err != nil {
			return nil, err
		}
	}
	output, err := a.runner.Run(ctx, command, args...)
	if err != nil {
		return nil, err
	}
	return parseListedInstallations(output, format), nil
}

func (a Actions) resolveManager(value string) string {
	manager := strings.ToLower(strings.TrimSpace(value))
	if manager != "" && manager != "host" {
		return normalizeManager(manager)
	}
	for _, candidate := range defaultManagers() {
		if _, err := a.lookPath(candidate); err == nil {
			return normalizeManager(candidate)
		}
	}
	return manager
}

func defaultManagers() []string {
	switch goruntime.GOOS {
	case "darwin":
		return []string{"brew", "port"}
	case "windows":
		return []string{"winget", "choco", "scoop"}
	default:
		return []string{"apt-get", "dnf", "pacman", "snap", "flatpak", "nix", "apk"}
	}
}

func normalizeManager(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "brew":
		return "homebrew"
	case "apt-get":
		return "apt"
	case "choco":
		return "chocolatey"
	case "port":
		return "macports"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func (a Actions) commandFor(manager string, operation installerprotocol.Operation, packageName, explicitCommand string, explicitArgs []string) (string, []string, error) {
	switch manager {
	case "shell":
		if operation != installerprotocol.OperationInstall || strings.TrimSpace(explicitCommand) == "" {
			return "", nil, errors.New("shell Manager supports install with an explicit command")
		}
		return explicitCommand, append([]string(nil), explicitArgs...), nil
	case "homebrew":
		return a.requireBinary(manager, "brew", homebrewArgs(operation, packageName))
	case "apt":
		return a.requireBinary(manager, "apt-get", aptArgs(operation, packageName), "sudo")
	case "dnf":
		return a.requireBinary(manager, "dnf", dnfArgs(operation, packageName), "sudo")
	case "pacman":
		return a.requireBinary(manager, "pacman", pacmanArgs(operation, packageName))
	case "winget":
		return a.requireBinary(manager, "winget", wingetArgs(operation, packageName))
	case "chocolatey":
		return a.requireBinary(manager, "choco", chocolateyArgs(operation, packageName))
	case "macports":
		return a.requireBinary(manager, "port", macportsArgs(operation, packageName), "sudo")
	case "snap":
		return a.requireBinary(manager, "snap", snapArgs(operation, packageName))
	case "flatpak":
		return a.requireBinary(manager, "flatpak", flatpakArgs(operation, packageName))
	case "nix":
		return a.requireBinary(manager, "nix", nixArgs(operation, packageName))
	case "apk":
		return a.requireBinary(manager, "apk", apkArgs(operation, packageName))
	case "scoop":
		return a.requireBinary(manager, "scoop", scoopArgs(operation, packageName))
	case "npm":
		return a.requireBinary(manager, "npm", npmArgs(operation, packageName))
	case "pnpm":
		return a.requireBinary(manager, "pnpm", pnpmArgs(operation, packageName))
	case "yarn":
		return a.requireBinary(manager, "yarn", yarnArgs(operation, packageName))
	case "pip":
		return a.requireAnyBinary(manager, []string{"pip3", "pip"}, pipArgs(operation, packageName))
	case "cargo":
		return a.requireBinary(manager, "cargo", cargoArgs(operation, packageName))
	case "gem":
		return a.requireBinary(manager, "gem", gemArgs(operation, packageName))
	case "composer":
		return a.requireBinary(manager, "composer", composerArgs(operation, packageName))
	default:
		return "", nil, fmt.Errorf("installer Manager %q is unavailable", manager)
	}
}

func (a Actions) requireBinary(manager, binary string, args []string, prefix ...string) (string, []string, error) {
	if _, err := a.lookPath(binary); err != nil {
		return "", nil, fmt.Errorf("%s is required for installer Manager %s: %w", binary, manager, err)
	}
	if len(prefix) == 0 {
		return binary, args, nil
	}
	return prefix[0], args, nil
}

func (a Actions) requireAnyBinary(manager string, binaries []string, args []string) (string, []string, error) {
	for _, binary := range binaries {
		if _, err := a.lookPath(binary); err == nil {
			return binary, args, nil
		}
	}
	return "", nil, fmt.Errorf("one of %s is required for installer Manager %s", strings.Join(binaries, ", "), manager)
}

func homebrewArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"uninstall", packageName}
	default:
		return []string{"upgrade", packageName}
	}
}

func aptArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"apt-get", "install", "-y", packageName}
	case installerprotocol.OperationRemove:
		return []string{"apt-get", "remove", "-y", packageName}
	default:
		return []string{"apt-get", "install", "--only-upgrade", "-y", packageName}
	}
}

func dnfArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"dnf", "install", "-y", packageName}
	case installerprotocol.OperationRemove:
		return []string{"dnf", "remove", "-y", packageName}
	default:
		return []string{"dnf", "upgrade", "-y", packageName}
	}
}

func pacmanArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"pacman", "-S", "--noconfirm", packageName}
	case installerprotocol.OperationRemove:
		return []string{"pacman", "-R", "--noconfirm", packageName}
	default:
		return []string{"pacman", "-Syu", "--noconfirm", packageName}
	}
}

func wingetArgs(operation installerprotocol.Operation, packageName string) []string {
	command := "upgrade"
	if operation == installerprotocol.OperationInstall {
		command = "install"
	} else if operation == installerprotocol.OperationRemove {
		command = "uninstall"
	}
	return []string{command, "--id", packageName, "--exact", "--accept-source-agreements", "--accept-package-agreements"}
}

func chocolateyArgs(operation installerprotocol.Operation, packageName string) []string {
	command := "upgrade"
	if operation == installerprotocol.OperationInstall {
		command = "install"
	} else if operation == installerprotocol.OperationRemove {
		command = "uninstall"
	}
	return []string{command, packageName, "-y"}
}

func macportsArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"port", "install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"port", "uninstall", packageName}
	default:
		return []string{"port", "upgrade", packageName}
	}
}

func snapArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"remove", packageName}
	default:
		return []string{"refresh", packageName}
	}
}

func flatpakArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", "--assumeyes", packageName}
	case installerprotocol.OperationRemove:
		return []string{"uninstall", "--assumeyes", packageName}
	default:
		return []string{"update", "--assumeyes", packageName}
	}
}

func nixArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"profile", "install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"profile", "remove", packageName}
	default:
		return []string{"profile", "upgrade", packageName}
	}
}

func apkArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"add", "--no-cache", packageName}
	case installerprotocol.OperationRemove:
		return []string{"del", packageName}
	default:
		return []string{"upgrade", packageName}
	}
}

func scoopArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"uninstall", packageName}
	default:
		return []string{"update", packageName}
	}
}

func npmArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", "--global", packageName}
	case installerprotocol.OperationRemove:
		return []string{"uninstall", "--global", packageName}
	default:
		return []string{"update", "--global", packageName}
	}
}

func pnpmArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"add", "--global", packageName}
	case installerprotocol.OperationRemove:
		return []string{"remove", "--global", packageName}
	default:
		return []string{"update", "--global", packageName}
	}
}

func yarnArgs(operation installerprotocol.Operation, packageName string) []string {
	action := "upgrade"
	if operation == installerprotocol.OperationInstall {
		action = "add"
	} else if operation == installerprotocol.OperationRemove {
		action = "remove"
	}
	return []string{"global", action, packageName}
}

func pipArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"uninstall", "-y", packageName}
	default:
		return []string{"install", "--upgrade", packageName}
	}
}

func cargoArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"uninstall", packageName}
	default:
		return []string{"install", "--force", packageName}
	}
}

func gemArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"install", packageName}
	case installerprotocol.OperationRemove:
		return []string{"uninstall", packageName}
	default:
		return []string{"update", packageName}
	}
}

func composerArgs(operation installerprotocol.Operation, packageName string) []string {
	switch operation {
	case installerprotocol.OperationInstall:
		return []string{"global", "require", packageName}
	case installerprotocol.OperationRemove:
		return []string{"global", "remove", packageName}
	default:
		return []string{"global", "update", packageName}
	}
}

func listCommand(manager string) (string, []string, string, error) {
	switch manager {
	case "homebrew":
		return "brew", []string{"list", "--versions"}, "whitespace", nil
	case "macports":
		return "port", []string{"installed"}, "port", nil
	case "chocolatey":
		return "choco", []string{"list", "--local-only", "--limit-output"}, "pipe", nil
	case "winget":
		return "winget", []string{"list", "--accept-source-agreements"}, "table", nil
	case "scoop":
		return "scoop", []string{"list"}, "table", nil
	case "apt":
		return "apt", []string{"list", "--installed"}, "apt", nil
	case "dnf":
		return "dnf", []string{"list", "installed"}, "whitespace", nil
	case "pacman":
		return "pacman", []string{"-Q"}, "whitespace", nil
	case "snap":
		return "snap", []string{"list"}, "table", nil
	case "flatpak":
		return "flatpak", []string{"list", "--app", "--columns=application,version"}, "whitespace", nil
	case "apk":
		return "apk", []string{"info", "-v"}, "apk", nil
	case "nix":
		return "nix", []string{"profile", "list", "--json"}, "nix-json", nil
	case "npm":
		return "npm", []string{"list", "--global", "--depth=0", "--json"}, "npm-json", nil
	case "pnpm":
		return "pnpm", []string{"list", "--global", "--depth=0", "--json"}, "npm-json", nil
	case "yarn":
		return "yarn", []string{"global", "list", "--json"}, "yarn-json", nil
	case "pip":
		return "pip3", []string{"list", "--format=json"}, "pip-json", nil
	case "cargo":
		return "cargo", []string{"install", "--list"}, "cargo", nil
	case "gem":
		return "gem", []string{"list", "--local"}, "gem", nil
	case "composer":
		return "composer", []string{"global", "show", "--format=json"}, "composer-json", nil
	default:
		return "", nil, "", fmt.Errorf("installer Manager %q does not support listing", manager)
	}
}

func parseListedInstallations(output []byte, format string) []installerprotocol.Installation {
	if format == "nix-json" {
		entries := parseNixProfileEntries(output)
		items := make([]installerprotocol.Installation, 0, len(entries))
		for _, entry := range entries {
			items = append(items, installerprotocol.Installation{Name: entry.Name, Version: entry.Version})
		}
		return items
	}
	items := []installerprotocol.Installation{}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		if line == "" || strings.HasPrefix(lower, "listing") || strings.HasPrefix(lower, "name ") || strings.HasPrefix(lower, "the following ports") {
			continue
		}
		var name, version string
		switch format {
		case "pipe":
			parts := strings.Split(line, "|")
			if len(parts) >= 2 {
				name, version = parts[0], parts[1]
			}
		case "apt":
			parts := strings.Fields(line)
			if len(parts) > 0 {
				name = strings.SplitN(parts[0], "/", 2)[0]
				if len(parts) > 1 {
					version = parts[1]
				}
			}
		case "port":
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				name = strings.TrimPrefix(parts[0], "/")
				version = strings.TrimPrefix(parts[1], "@")
			}
		case "apk":
			parts := strings.Fields(line)
			if len(parts) > 0 {
				name, version = splitAPKPackage(parts[0])
			}
		default:
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				name, version = parts[0], parts[1]
			}
		}
		name, version = normalizeField(name), normalizeField(version)
		if name == "" {
			continue
		}
		items = append(items, installerprotocol.Installation{Name: name, Version: version})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Name == items[j].Name {
			return items[i].Version < items[j].Version
		}
		return items[i].Name < items[j].Name
	})
	return items
}

func splitAPKPackage(value string) (string, string) {
	for index := 1; index+1 < len(value); index++ {
		if value[index] != '-' || value[index+1] < '0' || value[index+1] > '9' {
			continue
		}
		return value[:index], value[index+1:]
	}
	return value, ""
}
