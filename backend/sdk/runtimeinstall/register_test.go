package runtimeinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestRegisterUsesUserBootstrapWithoutReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix registration fixture; Windows flow has native-path tests")
	}
	dir := t.TempDir()
	c := testConfig("darwin")
	c.Executable = filepath.Join(t.TempDir(), "xalletd")
	if err := os.WriteFile(c.Executable, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	calls := 0
	run := func(ctx context.Context, binary string, args ...string) ([]byte, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("registration has no deadline")
		}
		if binary != "/bin/launchctl" || !reflect.DeepEqual(args, []string{"bootstrap", "gui/501", filepath.Join(dir, "com.xallet.runtime.plist")}) {
			t.Fatal("unexpected service manager invocation")
		}
		return nil, nil
	}
	result, err := register(context.Background(), c, dir, "darwin", 501, run)
	if err != nil || !result.Registered || !result.Created || calls != 1 {
		t.Fatalf("registration: %+v %v", result, err)
	}
	c.Port = 18092
	if _, err := register(context.Background(), c, dir, "darwin", 501, run); err == nil || calls != 1 {
		t.Fatal("conflicting definition reached service manager")
	}
}

func TestRegisterFailurePreservesPreparedDefinition(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix registration fixture; Windows flow has native-path tests")
	}
	dir := t.TempDir()
	c := testConfig("darwin")
	c.Executable = filepath.Join(t.TempDir(), "xalletd")
	if err := os.WriteFile(c.Executable, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	result, err := register(context.Background(), c, dir, "darwin", 501, func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("private diagnostic") })
	if err == nil || result.Registered || !result.Created {
		t.Fatal("manager failure misreported")
	}
	if _, err := os.Stat(result.Path); err != nil {
		t.Fatal("prepared definition removed after manager failure")
	}
}

func TestRegisterUnsupportedPlatformDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	for _, platform := range []string{"plan9"} {
		if _, err := register(context.Background(), testConfig(platform), dir, platform, 501, nil); err == nil {
			t.Fatal("unsupported registration accepted")
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("unsupported registration changed directory")
	}
}

func TestRegisterOversizedWindowsDefinitionDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	c := windowsConfig()
	c.Root = `C:\` + strings.Repeat("x", 10000)
	_, err := register(context.Background(), c, dir, "windows", -1, func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("oversized definition reached service manager")
		return nil, nil
	})
	if err == nil || !strings.Contains(err.Error(), "command limit") {
		t.Fatalf("expected pre-publication size rejection: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("oversized registration changed directory")
	}
}
