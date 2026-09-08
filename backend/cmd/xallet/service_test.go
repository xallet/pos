package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServicePrepareWritesOnlySelectedDefinition(t *testing.T) {
	dir := t.TempDir()
	args := []string{"prepare", "--platform", "linux", "--executable", "/opt/xallet/xalletd", "--root", "/opt/xallet", "--data-root", "/private/state", "--directory", dir}
	for _, created := range []bool{true, false} {
		var out strings.Builder
		if err := commandService(context.Background(), args, &out); err != nil {
			t.Fatal(err)
		}
		var publication struct {
			Path    string
			Created bool
		}
		if err := json.Unmarshal([]byte(out.String()), &publication); err != nil {
			t.Fatal(err)
		}
		if publication.Path != filepath.Join(dir, "xalletd.service") || publication.Created != created {
			t.Fatal("incorrect publication result")
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("unexpected files written")
	}
	var out strings.Builder
	if err := commandService(context.Background(), append(args, "--port", "18092"), &out); err == nil || out.Len() != 0 {
		t.Fatal("conflicting definition accepted or success emitted")
	}
}

func TestServiceRenderIsOffline(t *testing.T) {
	t.Setenv("XALLET_URL", "not a URL")
	var out strings.Builder
	err := run(context.Background(), []string{"service", "render", "--platform", "linux", "--executable", "/opt/xallet/xalletd", "--root", "/opt/xallet", "--data-root", "/private/state", "--ipc-root", "/private/ipc"}, &out, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Name, Content string }
	if err := json.Unmarshal([]byte(out.String()), &result); err != nil {
		t.Fatal(err)
	}
	if result.Name != "xalletd.service" || !strings.Contains(result.Content, "XALLET_IPC_ROOT=/private/ipc") {
		t.Fatal("wrong service definition")
	}
}

func TestServiceRenderRejectsIncompleteInput(t *testing.T) {
	for _, args := range [][]string{{"render"}, {"install"}, {"render", "--port", "0"}, {"render", "--unknown", "x"}} {
		if err := commandService(context.Background(), args, io.Discard); err == nil {
			t.Fatal("invalid render accepted")
		}
	}
}
