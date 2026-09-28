package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPackageBoundariesRejectsPrivateKernelAndDatabaseImports(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "pkg", "backend")
	if err := os.MkdirAll(filepath.Join(backendRoot, "cmd", "xallet-package-test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/xallet/xallet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pluginFile := filepath.Join(backendRoot, "cmd", "xallet-package-test", "main.go")
	contents := "package main\nimport (\n _ \"github.com/xallet/xallet/kernel\"\n _ \"database/sql\"\n)\n"
	if err := os.WriteFile(pluginFile, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	violations, err := checkPackageBoundaries(root)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "kernel implementation") || !strings.Contains(joined, "direct database dependency") {
		t.Fatalf("expected private boundary violations, got %v", violations)
	}
}

func TestCheckPackageBoundariesAllowsMigrationWorkerDatabaseDependency(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "pkg", "backend")
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers", "database-migrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/xallet/xallet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	violations, err := checkPackageBoundaries(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Fatalf("migration Worker should be excluded from provider dependency checks: %v", violations)
	}
}

func TestCheckPackageBoundariesAcceptsPublishedModuleRoot(t *testing.T) {
	root := t.TempDir()
	for _, directory := range []string{
		filepath.Join(root, "cmd"),
		filepath.Join(root, "components", "workers"),
	} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/xallet/xallet\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	violations, err := checkPackageBoundaries(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Fatalf("published module root should satisfy the boundary checker: %v", violations)
	}
}

func TestCheckPackageBoundariesRejectsCommandComponentImplementationImport(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "pkg", "backend")
	commandRoot := filepath.Join(backendRoot, "cmd", "xpost")
	if err := os.MkdirAll(commandRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/xallet/xallet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contents := "package main\nimport _ \"github.com/xallet/xallet/components/organizers/webview-organizer/cdp\"\n"
	if err := os.WriteFile(filepath.Join(commandRoot, "main.go"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	violations, err := checkPackageBoundaries(root)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "command imports a component implementation path") {
		t.Fatalf("expected command implementation boundary violation, got %v", violations)
	}
}

func TestCheckPackageBoundariesRejectsXalletdPackageImport(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "pkg", "backend")
	commandRoot := filepath.Join(backendRoot, "cmd", "xalletd")
	if err := os.MkdirAll(commandRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backendRoot, "components"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/xallet/xallet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contents := "package main\nimport _ \"github.com/xallet/xallet/components/organizers/software-probe\"\n"
	if err := os.WriteFile(filepath.Join(commandRoot, "main.go"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	violations, err := checkPackageBoundaries(root)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "xalletd imports Package implementation") {
		t.Fatalf("expected xalletd Package import violation, got %v", violations)
	}
}

func TestCheckPackageBoundariesRejectsPublicSDKPackageImport(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "pkg", "backend")
	sdkRoot := filepath.Join(backendRoot, "sdk", "test")
	if err := os.MkdirAll(sdkRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/xallet/xallet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contents := "package test\nimport _ \"github.com/xallet/xallet/components/workers/process-runner\"\n"
	if err := os.WriteFile(filepath.Join(sdkRoot, "sdk.go"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	violations, err := checkPackageBoundaries(root)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "public SDK imports Package implementation") {
		t.Fatalf("expected public SDK Package boundary violation, got %v", violations)
	}
}

func TestCheckPackageBoundariesRejectsForeignComponentImport(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "pkg", "backend")
	pythonRoot := filepath.Join(backendRoot, "components", "builders", "python-builder")
	toolchainRoot := filepath.Join(backendRoot, "components", "builders", "toolchain-observer")
	if err := os.MkdirAll(pythonRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(toolchainRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/xallet/xallet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contents := "package python\nimport _ \"github.com/xallet/xallet/components/builders/toolchain-observer\"\n"
	if err := os.WriteFile(filepath.Join(pythonRoot, "builder.go"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	violations, err := checkPackageBoundaries(root)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "another component's implementation path") {
		t.Fatalf("expected foreign component boundary violation, got %v", violations)
	}
}

func TestForeignComponentImportsAreRejected(t *testing.T) {
	const backendRoot = "/repo/pkg/backend"
	tests := []struct {
		name    string
		path    string
		root    string
		foreign bool
	}{
		{name: "same component", path: modulePrefix + "components/builders/toolchain-observer", root: "/repo/pkg/backend/components/builders/toolchain-observer", foreign: false},
		{name: "same component subpackage", path: modulePrefix + "components/builders/toolchain-observer/catalog", root: "/repo/pkg/backend/components/builders/toolchain-observer", foreign: false},
		{name: "sibling component", path: modulePrefix + "components/managers/installer-manager", root: "/repo/pkg/backend/components/builders/toolchain-observer", foreign: true},
		{name: "public SDK", path: modulePrefix + "sdk/builderpackage", root: "/repo/pkg/backend/components/builders/toolchain-observer", foreign: false},
		{name: "command facade", path: modulePrefix + "cmd/xallet-package-toolchain-observer", root: "/repo/pkg/backend/components/builders/toolchain-observer", foreign: false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			got := isForeignComponentImport(testCase.path, testCase.root, backendRoot)
			if got != testCase.foreign {
				t.Fatalf("isForeignComponentImport(%q) = %t, want %t", testCase.path, got, testCase.foreign)
			}
		})
	}
}

func TestCheckPackageArtifactsAcceptsManifestCommandImplementationAndTests(t *testing.T) {
	root := t.TempDir()
	writeArtifactFixture(t, root, true)

	violations, err := checkPackageArtifacts(root, filepath.Join(root, "pkg", "backend"))
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Fatalf("unexpected Package artifact violations: %v", violations)
	}
}

func TestCheckPackageArtifactsRejectsMissingManifestPackageTest(t *testing.T) {
	root := t.TempDir()
	writeArtifactFixture(t, root, false)

	violations, err := checkPackageArtifacts(root, filepath.Join(root, "pkg", "backend"))
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "scoped implementation") || !strings.Contains(joined, "no Go tests") {
		t.Fatalf("expected scoped implementation and test violations, got %v", violations)
	}
}

func writeArtifactFixture(t *testing.T, root string, withTest bool) {
	t.Helper()
	componentRoot := filepath.Join(root, "pkg", "backend", "components", "workers", "demo")
	commandRoot := filepath.Join(root, "pkg", "backend", "cmd", "xallet-package-demo")
	manifestRoot := filepath.Join(root, "infra", "registry", "plugins")
	for _, path := range []string{componentRoot, commandRoot, manifestRoot} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeArtifactFile(t, filepath.Join(manifestRoot, "demo.xallet.yaml"), "id: xallet.io/demo\nexecutable: dist/packages/xallet-package-demo\n")
	writeArtifactFile(t, filepath.Join(commandRoot, "main.go"), "package main\n\nimport _ \"github.com/xallet/xallet/components/workers/demo\"\n\nfunc main() {}\n")
	writeArtifactFile(t, filepath.Join(componentRoot, "demo.go"), "package demo\n")
	if withTest {
		writeArtifactFile(t, filepath.Join(componentRoot, "demo_test.go"), "package demo\n\nimport \"testing\"\n\nfunc TestDemo(t *testing.T) {}\n")
	}
}

func writeArtifactFile(t *testing.T, path, payload string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
}
