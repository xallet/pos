package runtimeinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestServiceActionUsesTheNativeSupervisor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native supervisor fixture is Unix-specific")
	}
	var binary string
	var args []string
	err := serviceAction(context.Background(), runtime.GOOS, "start", func(_ context.Context, gotBinary string, gotArgs ...string) ([]byte, error) {
		binary = gotBinary
		args = gotArgs
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		if binary != "/bin/launchctl" || !reflect.DeepEqual(args, []string{"kickstart", "-k", launchAgentDomain() + "/com.xallet"}) {
			t.Fatalf("unexpected macOS start command: %s %v", binary, args)
		}
	} else if binary != "/usr/bin/systemctl" || !reflect.DeepEqual(args, []string{"--user", "start", "xalletd.service"}) {
		t.Fatalf("unexpected Linux start command: %s %v", binary, args)
	}
}

func TestCleanupLegacyRemovesOnlyTheDevelopmentDefinition(t *testing.T) {
	directory := t.TempDir()
	legacy := filepath.Join(directory, "com.xallet.runtime.plist")
	other := filepath.Join(directory, "com.xallet.plist")
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	var calls int
	err := cleanupLegacy(context.Background(), directory, func(context.Context, string, ...string) ([]byte, error) {
		calls++
		return nil, errors.New("not loaded")
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("launchctl was called %d times", calls)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("legacy definition was not removed")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("current definition was changed")
	}
}

func TestStatusReportsDefinitionAndManagerState(t *testing.T) {
	directory := t.TempDir()
	definitionName := "xalletd.service"
	if runtime.GOOS == "darwin" {
		definitionName = "com.xallet.plist"
	}
	definition := filepath.Join(directory, definitionName)
	if err := os.WriteFile(definition, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Config{Platform: runtime.GOOS, DataRoot: filepath.Join(t.TempDir(), "State"), Port: 65534}
	status, err := status(context.Background(), c, directory, func(_ context.Context, binary string, args ...string) ([]byte, error) {
		if runtime.GOOS == "darwin" {
			if binary != "/bin/launchctl" || !reflect.DeepEqual(args, []string{"print", launchAgentDomain() + "/com.xallet"}) {
				t.Fatalf("unexpected status command: %s %v", binary, args)
			}
			return []byte("service = com.xallet"), nil
		}
		return []byte("LoadState=loaded\nActiveState=active\n"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed || !status.Active || status.DaemonReady {
		t.Fatalf("unexpected service status: %+v", status)
	}
}
