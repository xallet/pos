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
