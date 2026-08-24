package runtime

import (
	"bufio"
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func discoverPackageManagers(ctx context.Context) ([]HostRuntimePackage, []HostRuntimeInstallation, []HostRuntimeRelation) {
	var managers []HostRuntimePackage
	var installations []HostRuntimeInstallation
	var relations []HostRuntimeRelation
	if runtime.GOOS == "darwin" {
		managers, installations, relations = appendPackageManager(ctx, managers, installations, relations, "homebrew", "Homebrew", "installer", "brew", []string{"package.list", "package.install"}, "list", "--versions")
	}
	if runtime.GOOS == "windows" {
		managers, installations, relations = appendPackageManager(ctx, managers, installations, relations, "chocolatey", "Chocolatey", "installer", "choco", []string{"package.list"}, "list", "--local-only", "--limit-output")
	}
	managers = append(managers, discoverAdditionalInstallerManagers()...)
	return managers, installations, relations
}

func discoverAdditionalInstallerManagers() []HostRuntimePackage {
	type candidate struct{ id, name, binary string }
	var candidates []candidate
	switch runtime.GOOS {
	case "linux":
		candidates = []candidate{{"apt", "APT", "apt-get"}, {"dnf", "DNF", "dnf"}, {"pacman", "Pacman", "pacman"}}
	case "windows":
		candidates = []candidate{{"winget", "WinGet", "winget"}}
	}
	now := time.Now().UTC()
	managers := []HostRuntimePackage{}
	for _, candidate := range candidates {
		if _, err := exec.LookPath(candidate.binary); err != nil {
			continue
		}
		managers = append(managers, HostRuntimePackage{Schema: "xallet.runtime.package.v1", ID: packageManagerPackageID(candidate.id), Name: candidate.name, Roles: []PackageRole{PackageRoleManager}, SourceKind: "installer", Capabilities: []string{"package.install"}, Ownership: "observed", Status: "available", ObservedAt: now})
	}
	return managers
}

func appendPackageManager(ctx context.Context, managers []HostRuntimePackage, installations []HostRuntimeInstallation, relations []HostRuntimeRelation, id, name, kind, binary string, capabilities []string, args ...string) ([]HostRuntimePackage, []HostRuntimeInstallation, []HostRuntimeRelation) {
	if _, err := exec.LookPath(binary); err != nil {
		return managers, installations, relations
	}
	version := ""
	if output, versionErr := exec.CommandContext(ctx, binary, "--version").Output(); versionErr == nil {
		version = strings.TrimSpace(string(output))
	}
	now := time.Now().UTC()
	managerID := packageManagerPackageID(id)
	managers = append(managers, HostRuntimePackage{Schema: "xallet.runtime.package.v1", ID: managerID, Name: name, Roles: []PackageRole{PackageRoleManager}, SourceKind: kind, Version: version, Capabilities: capabilities, Ownership: "observed", Status: "available", ObservedAt: now})
	output, err := exec.CommandContext(ctx, binary, args...).Output()
	if err != nil {
		return managers, installations, relations
	}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		parts := strings.FieldsFunc(strings.TrimSpace(scanner.Text()), func(r rune) bool { return r == '|' || r == ' ' || r == '\t' })
		if len(parts) < 2 {
			continue
		}
		packageID := "package:" + id + "/" + parts[0]
		installations = append(installations, HostRuntimeInstallation{Schema: "xallet.runtime.installation.v1", ID: packageID, Name: parts[0], Version: parts[1], PackageID: managerID, Status: "installed", ObservedAt: now})
		relations = append(relations, HostRuntimeRelation{Schema: "xallet.runtime.relation.v1", From: managerID, To: packageID, Kind: "installs", Evidence: []string{"manager.list"}, Confidence: "high", ObservedAt: now})
	}
	return managers, installations, relations
}

func packageManagerPackageID(id string) string { return "package:manager/" + id }
