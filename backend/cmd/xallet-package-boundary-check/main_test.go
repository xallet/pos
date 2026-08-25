package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPackageBoundariesRejectsPrivateKernelAndDatabaseImports(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "backend")
	if err := os.MkdirAll(filepath.Join(backendRoot, "cmd", "xallet-plugin-test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/akive/xallet/backend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pluginFile := filepath.Join(backendRoot, "cmd", "xallet-plugin-test", "main.go")
	contents := "package main\nimport (\n _ \"github.com/akive/xallet/backend/kernel\"\n _ \"database/sql\"\n)\n"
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
	backendRoot := filepath.Join(root, "backend")
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers", "database-migrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/akive/xallet/backend\n"), 0o644); err != nil {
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

func TestCheckPackageBoundariesRejectsCommandComponentImplementationImport(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "backend")
	commandRoot := filepath.Join(backendRoot, "cmd", "xpost")
	if err := os.MkdirAll(commandRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/akive/xallet/backend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contents := "package main\nimport _ \"github.com/akive/xallet/backend/components/organizers/webview-organizer/cdp\"\n"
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

func TestCheckPackageBoundariesRejectsPublicSDKPackageImport(t *testing.T) {
	root := t.TempDir()
	backendRoot := filepath.Join(root, "backend")
	sdkRoot := filepath.Join(backendRoot, "sdk", "test")
	if err := os.MkdirAll(sdkRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(backendRoot, "components", "workers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backendRoot, "go.mod"), []byte("module github.com/akive/xallet/backend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contents := "package test\nimport _ \"github.com/akive/xallet/backend/components/workers/process-runner\"\n"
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
