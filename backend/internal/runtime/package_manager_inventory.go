package runtime

import (
	"bufio"
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func discoverPackageManagers(ctx context.Context) ([]HostRuntimeManager, []HostRuntimePackage, []HostRuntimeRelation) {
	var managers []HostRuntimeManager
	var packages []HostRuntimePackage
	var relations []HostRuntimeRelation
	if runtime.GOOS == "darwin" {
		managers, packages, relations = appendManager(ctx, managers, packages, relations, "homebrew", "Homebrew", "installer", "brew", []string{"package.list"}, "list", "--versions")
	}
	if runtime.GOOS == "windows" {
		managers, packages, relations = appendManager(ctx, managers, packages, relations, "chocolatey", "Chocolatey", "installer", "choco", []string{"package.list"}, "list", "--local-only", "--limit-output")
	}
	return managers, packages, relations
}

func appendManager(ctx context.Context, managers []HostRuntimeManager, packages []HostRuntimePackage, relations []HostRuntimeRelation, id, name, kind, binary string, capabilities []string, args ...string) ([]HostRuntimeManager, []HostRuntimePackage, []HostRuntimeRelation) {
	path, err := exec.LookPath(binary)
	if err != nil {
		return managers, packages, relations
	}
	version := ""
	if output, versionErr := exec.CommandContext(ctx, binary, "--version").Output(); versionErr == nil {
		version = strings.TrimSpace(string(output))
	}
	now := time.Now().UTC()
	managers = append(managers, HostRuntimeManager{Schema: "xallet.runtime.manager.v1", ID: "manager:" + id, Name: name, ManagerType: kind, Version: version, Binary: path, Capabilities: capabilities, Ownership: "observed", ObservedAt: now})
	output, err := exec.CommandContext(ctx, binary, args...).Output()
	if err != nil {
		return managers, packages, relations
	}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		parts := strings.FieldsFunc(strings.TrimSpace(scanner.Text()), func(r rune) bool { return r == '|' || r == ' ' || r == '\t' })
		if len(parts) < 2 {
			continue
		}
		packageID := "package:" + id + "/" + parts[0]
		packages = append(packages, HostRuntimePackage{Schema: "xallet.runtime.package.v1", ID: packageID, Name: parts[0], Version: parts[1], ManagerID: "manager:" + id, Status: "installed", ObservedAt: now})
		relations = append(relations, HostRuntimeRelation{Schema: "xallet.runtime.relation.v1", From: "manager:" + id, To: packageID, Kind: "manages", Evidence: []string{"manager.list"}, Confidence: "high", ObservedAt: now})
	}
	return managers, packages, relations
}
