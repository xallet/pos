package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const databaseMigrationProtocol = "xallet.database.v1"

// DatabaseMigrator owns schema evolution for a durable control-plane
// database. The runtime only needs a narrow contract so the implementation
// can be a PHP Worker today and a different Worker in the future.
type DatabaseMigrator interface {
	Migrate(context.Context, string) error
}

// ProcessDatabaseMigrator invokes a migration Worker over stdin/stdout. The
// Worker receives one JSON request and returns one JSON response, keeping the
// PHP process isolated from the long-running Go kernel.
type ProcessDatabaseMigrator struct {
	Executable     string
	Arguments      []string
	MigrationsPath string
	Timeout        time.Duration
}

type databaseMigrationRequest struct {
	Protocol       string `json:"protocol"`
	Operation      string `json:"operation"`
	Database       string `json:"database"`
	MigrationsPath string `json:"migrations_path,omitempty"`
}

type databaseMigrationResponse struct {
	Protocol string   `json:"protocol"`
	OK       bool     `json:"ok"`
	Applied  []string `json:"applied,omitempty"`
	Message  string   `json:"message,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// NewProcessDatabaseMigrator resolves the installed migration Worker before
// its source-development location. XALLET_DATABASE_MIGRATOR_BIN takes
// precedence for releases that bundle a Static PHP executable.
func NewProcessDatabaseMigrator(root string) (*ProcessDatabaseMigrator, error) {
	packageRoot := databaseMigratorRoot(root)
	migrationsPath := filepath.Join(packageRoot, "database", "migrations")

	if configured := strings.TrimSpace(os.Getenv("XALLET_DATABASE_MIGRATOR_BIN")); configured != "" {
		return &ProcessDatabaseMigrator{
			Executable:     configured,
			MigrationsPath: migrationsPath,
			Timeout:        2 * time.Minute,
		}, nil
	}

	staticBinary := filepath.Join(packageRoot, "bin", "xallet-migrate")
	if info, err := os.Stat(staticBinary); err == nil && !info.IsDir() {
		return &ProcessDatabaseMigrator{
			Executable:     staticBinary,
			MigrationsPath: migrationsPath,
			Timeout:        2 * time.Minute,
		}, nil
	}

	phpScript := filepath.Join(packageRoot, "bin", "xallet-migrate.php")
	if info, err := os.Stat(phpScript); err == nil && !info.IsDir() {
		return &ProcessDatabaseMigrator{
			Executable:     "php",
			Arguments:      []string{phpScript},
			MigrationsPath: migrationsPath,
			Timeout:        2 * time.Minute,
		}, nil
	}

	return nil, fmt.Errorf("database migration Worker not found under %s; build the Static PHP Worker or set XALLET_DATABASE_MIGRATOR_BIN", packageRoot)
}

// databaseMigratorRoot resolves the Worker from the repository's scoped
// component tree. The packages path is retained only for packaged layouts
// produced before Workers were moved under components; source development
// always prefers the current component path.
func databaseMigratorRoot(root string) string {
	candidates := []string{
		filepath.Join(root, "components", "workers", "database-migrator"),
		filepath.Join(root, "backend", "components", "workers", "database-migrator"),
		filepath.Join(root, "backend", "packages", "workers", "database-migrator"),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return candidates[0]
}

// DatabasePath returns the durable control-plane path used by OpenControlPlane.
// An empty state path denotes the in-process memory database and cannot be
// migrated by a separate process.
func DatabasePath(statePath string) string {
	if strings.TrimSpace(statePath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(statePath), "control.db")
}

func (m *ProcessDatabaseMigrator) Migrate(ctx context.Context, databasePath string) error {
	if m == nil {
		return errors.New("database migration Worker is nil")
	}
	if strings.TrimSpace(databasePath) == "" {
		return errors.New("database migration path is empty")
	}
	if strings.TrimSpace(m.Executable) == "" {
		return errors.New("database migration Worker executable is empty")
	}

	if err := os.MkdirAll(filepath.Dir(databasePath), 0o755); err != nil {
		return fmt.Errorf("create database directory: %w", err)
	}

	if m.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.Timeout)
		defer cancel()
	}

	args := append([]string(nil), m.Arguments...)
	cmd := exec.CommandContext(ctx, m.Executable, args...)
	payload, err := json.Marshal(databaseMigrationRequest{
		Protocol:       databaseMigrationProtocol,
		Operation:      "migrate",
		Database:       databasePath,
		MigrationsPath: m.MigrationsPath,
	})
	if err != nil {
		return fmt.Errorf("encode database migration request: %w", err)
	}
	cmd.Stdin = bytes.NewReader(append(payload, '\n'))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("run database migration Worker: %w", ctx.Err())
		}
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return fmt.Errorf("run database migration Worker: %w: %s", err, message)
		}
		return fmt.Errorf("run database migration Worker: %w", err)
	}

	var response databaseMigrationResponse
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &response); err != nil {
		return fmt.Errorf("decode database migration Worker response: %w", err)
	}
	if response.Protocol != databaseMigrationProtocol {
		return fmt.Errorf("database migration Worker protocol %q does not match %q", response.Protocol, databaseMigrationProtocol)
	}
	if !response.OK {
		message := strings.TrimSpace(response.Error)
		if message == "" {
			message = strings.TrimSpace(response.Message)
		}
		if message == "" {
			message = "Worker reported an unsuccessful migration"
		}
		return errors.New(message)
	}
	return nil
}
