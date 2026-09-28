package main

import (
	"errors"
	"flag"
	"io"
	"testing"
)

func TestStartupOptionsDefaultsAndPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		args []string
		want startupOptions
	}{
		{"default", nil, nil, startupOptions{".", "/user/state", "/user/state", "127.0.0.1:8090", "platform"}},
		{"environment root", map[string]string{"XALLET_ROOT": "/install"}, nil, startupOptions{"/install", "/install", "/install", "127.0.0.1:8090", "platform"}},
		{"flag root", nil, []string{"--root", "/install"}, startupOptions{"/install", "/install", "/install", "127.0.0.1:8090", "platform"}},
		{"explicit", map[string]string{"XALLET_ROOT": "/old", "XALLET_DATA_ROOT": "/old-state", "XALLET_IPC_ROOT": "/old-ipc", "XALLET_BIND": "127.0.0.1:9999", "XALLET_NODE_KEY_PROVIDER": "platform"}, []string{"--root", "/install", "--data-root", "/data", "--ipc-root", "/ipc", "--bind", "127.0.0.1:18092", "--node-key-provider", "file"}, startupOptions{"/install", "/data", "/ipc", "127.0.0.1:18092", "file"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseStartupOptions(tc.args, func(k string) string { return tc.env[k] }, "/user/state", io.Discard)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, want %+v: %v", got, tc.want, err)
			}
		})
	}
}

func TestStartupOptionsRejectUnsupportedInput(t *testing.T) {
	for _, args := range [][]string{{"extra"}, {"--unknown"}, {"--root", ""}, {"--bind", ""}, {"--node-key-provider", "unknown"}} {
		if _, err := parseStartupOptions(args, func(string) string { return "" }, "/state", io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if _, err := parseStartupOptions([]string{"--help"}, func(string) string { return "" }, "/state", io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Fatal("help did not exit cleanly")
	}
}
