package runtimeinstall

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWindowsRegisterUsesRenderedDefinition(t *testing.T) {
	for _, fails := range []bool{false, true} {
		t.Run(map[bool]string{false: "registered", true: "manager failure"}[fails], func(t *testing.T) {
			dir := t.TempDir()
			c := windowsConfig()
			c.Executable = filepath.Join(t.TempDir(), "xalletd.exe")
			if err := os.WriteFile(c.Executable, []byte("fixture, never executed"), 0600); err != nil {
				t.Fatal(err)
			}
			definition, err := Render(c)
			if err != nil {
				t.Fatal(err)
			}
			command, err := windowsRegistrationCommand(c.UserID, definition.Content)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			result, err := register(context.Background(), c, dir, "windows", -1, func(ctx context.Context, binary string, args ...string) ([]byte, error) {
				calls++
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing command deadline")
				}
				if binary != "powershell.exe" || !reflect.DeepEqual(args, []string{"-NoProfile", "-NonInteractive", "-EncodedCommand", command}) {
					t.Fatal("unexpected registration command")
				}
				if fails {
					return nil, errors.New("private manager diagnostic")
				}
				return nil, nil
			})
			if calls != 1 || !result.Created || result.Registered == fails || (err != nil) != fails {
				t.Fatalf("result: %+v, error: %v, calls: %d", result, err, calls)
			}
			value, readErr := os.ReadFile(result.Path)
			if readErr != nil || string(value) != definition.Content {
				t.Fatal("prepared definition missing or changed")
			}
			if err != nil && strings.Contains(err.Error(), "private manager diagnostic") {
				t.Fatal("manager diagnostic leaked")
			}
		})
	}
}

// Parse only: never evaluate the registration script or contact Task Scheduler.
func TestWindowsRegistrationPassesNativePowerShellParser(t *testing.T) {
	d, err := Render(windowsConfig())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := windowsRegistrationCommand(`MACHINE\O'Neil`, d.Content)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := nativePowerShellPath()
	if err != nil {
		t.Fatal(err)
	}
	script := `$ErrorActionPreference = 'Stop'
trap { exit 1 }
$source = [Text.Encoding]::Unicode.GetString([Convert]::FromBase64String('` + encoded + `'))
$tokens = $null
$parseErrors = $null
$null = [System.Management.Automation.Language.Parser]::ParseInput($source, [ref]$tokens, [ref]$parseErrors)
if ($parseErrors.Count -ne 0) { exit 1 }
exit 0
`
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-NoProfile", "-NonInteractive", "-Command", "-")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PowerShell parse failed: %v: %s", err, output)
	}
}
