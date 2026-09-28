package runtimeinstall

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestLinuxRegisterRequiresMissingUnit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux registration uses Unix path fixtures")
	}
	for _, query := range []string{"LoadState=not-found\nFragmentPath=\n", "LoadState=loaded\nFragmentPath=/other\n", "LoadState=not-found\nOther=\n", "access denied", "LoadState=not-found\nFragmentPath=\nFragmentPath=\n"} {
		dir := t.TempDir()
		c := testConfig("linux")
		c.Executable = filepath.Join(t.TempDir(), "xalletd")
		if err := os.WriteFile(c.Executable, []byte("fixture"), 0700); err != nil {
			t.Fatal(err)
		}
		calls := 0
		run := func(ctx context.Context, binary string, args ...string) ([]byte, error) {
			calls++
			if binary != "/usr/bin/systemctl" {
				t.Fatal("unexpected manager")
			}
			if calls == 1 {
				if !reflect.DeepEqual(args, []string{"--user", "show", "xalletd.service", "--property=LoadState", "--property=FragmentPath"}) {
					t.Fatal("missing preflight")
				}
				return []byte(query), nil
			}
			if !reflect.DeepEqual(args, []string{"--user", "enable", "--now", filepath.Join(dir, "xalletd.service")}) {
				t.Fatal("unexpected activation")
			}
			return nil, nil
		}
		result, err := register(context.Background(), c, dir, "linux", 1000, run)
		if query == "LoadState=not-found\nFragmentPath=\n" {
			if err != nil || !result.Registered || calls != 2 {
				t.Fatalf("register: %+v %v", result, err)
			}
		} else {
			if err == nil || calls != 1 {
				t.Fatal("uncertain or existing unit admitted")
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 0 {
				t.Fatal("rejected registration wrote files")
			}
		}
	}
}
