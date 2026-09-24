package runtime

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestDatabasePath(t *testing.T) {
	tests := []struct {
		statePath string
		want      string
	}{
		{statePath: "", want: ""},
		{statePath: "/tmp/xallet/.xallet/state.json", want: "/tmp/xallet/.xallet/control.db"},
	}
	for _, test := range tests {
		if got := DatabasePath(test.statePath); got != test.want {
			t.Fatalf("DatabasePath(%q) = %q, want %q", test.statePath, got, test.want)
		}
	}
}

func TestProcessDatabaseMigratorUsesJSONLinesIPC(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test Worker uses a POSIX shell")
	}

	worker := filepath.Join(t.TempDir(), "worker")
	workerBody := "#!/bin/sh\nread request\nprintf '%s\\n' '{\"protocol\":\"xallet.database.v1\",\"ok\":true}'\n"
	if err := os.WriteFile(worker, []byte(workerBody), 0o755); err != nil {
		t.Fatal(err)
	}

	migrator := &ProcessDatabaseMigrator{
		Executable: worker,
		Timeout:    5 * time.Second,
	}
	if err := migrator.Migrate(context.Background(), filepath.Join(t.TempDir(), "control.db")); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
}

func TestNewProcessDatabaseMigratorUsesScopedComponentWorker(t *testing.T) {
	root := t.TempDir()
	workerRoot := filepath.Join(root, "backend", "components", "workers", "database-migrator")
	workerScript := filepath.Join(workerRoot, "bin", "xallet-migrate.php")
	if err := os.MkdirAll(filepath.Dir(workerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workerScript, []byte("<?php\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	migrator, err := NewProcessDatabaseMigrator(root)
	if err != nil {
		t.Fatalf("NewProcessDatabaseMigrator() error = %v", err)
	}
	if migrator.Executable != "php" {
		t.Fatalf("Executable = %q, want php", migrator.Executable)
	}
	if len(migrator.Arguments) != 1 || migrator.Arguments[0] != workerScript {
		t.Fatalf("Arguments = %v, want [%s]", migrator.Arguments, workerScript)
	}
	wantMigrations := filepath.Join(workerRoot, "database", "migrations")
	if migrator.MigrationsPath != wantMigrations {
		t.Fatalf("MigrationsPath = %q, want %q", migrator.MigrationsPath, wantMigrations)
	}
}

func TestNewProcessDatabaseMigratorUsesInstalledWorkerBeforeSourceTree(t *testing.T) {
	root := t.TempDir()
	workerRoot := filepath.Join(root, "components", "workers", "database-migrator")
	workerScript := filepath.Join(workerRoot, "bin", "xallet-migrate.php")
	if err := os.MkdirAll(filepath.Dir(workerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workerScript, []byte("<?php\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	migrator, err := NewProcessDatabaseMigrator(root)
	if err != nil {
		t.Fatal(err)
	}
	if migrator.Executable != "php" || len(migrator.Arguments) != 1 || migrator.Arguments[0] != workerScript {
		t.Fatalf("installed Worker was not selected: %+v", migrator)
	}
}

func TestNewProcessDatabaseMigratorKeepsPackagedWorkerFallback(t *testing.T) {
	root := t.TempDir()
	workerRoot := filepath.Join(root, "backend", "packages", "workers", "database-migrator")
	workerScript := filepath.Join(workerRoot, "bin", "xallet-migrate.php")
	if err := os.MkdirAll(filepath.Dir(workerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workerScript, []byte("<?php\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	migrator, err := NewProcessDatabaseMigrator(root)
	if err != nil {
		t.Fatalf("NewProcessDatabaseMigrator() error = %v", err)
	}
	if len(migrator.Arguments) != 1 || migrator.Arguments[0] != workerScript {
		t.Fatalf("Arguments = %v, want [%s]", migrator.Arguments, workerScript)
	}
}
