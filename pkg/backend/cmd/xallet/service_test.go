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

func TestServiceUsageIncludesBackendLifecycle(t *testing.T) {
	var out strings.Builder
	if err := commandService(context.Background(), []string{"help"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{"service install", "service upgrade", "service status", "service uninstall", "cleanup-legacy", "--replace-legacy"} {
		if !strings.Contains(out.String(), fragment) {
			t.Fatalf("service usage missing %q", fragment)
		}
	}
}

func TestServiceLifecycleRejectsLegacyReplacementFlag(t *testing.T) {
	if err := commandService(context.Background(), []string{"status", "--replace-legacy"}, io.Discard); err == nil {
		t.Fatal("lifecycle command accepted legacy replacement flag")
	}
}

func TestMacOSServiceDefinitionBelongsToBackendInstallation(t *testing.T) {
	t.Setenv("XALLET_URL", "not a URL")
	dir := t.TempDir()
	var out strings.Builder
	err := run(context.Background(), []string{
		"service", "prepare", "--platform", "darwin",
		"--executable", "/opt/xallet/xalletd", "--root", "/opt/xallet",
		"--data-root", "/private/xallet-state", "--ipc-root", "/private/xallet-ipc",
		"--directory", dir,
	}, &out, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var publication struct {
		Path    string
		Created bool
	}
	if err := json.Unmarshal([]byte(out.String()), &publication); err != nil {
		t.Fatal(err)
	}
	if publication.Path != filepath.Join(dir, "com.xallet.plist") || !publication.Created {
		t.Fatalf("unexpected backend definition: %+v", publication)
	}
	content, err := os.ReadFile(publication.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		`<key>Label</key><string>com.xallet</string>`,
		`<key>ProgramArguments</key><array><string>/opt/xallet/xalletd</string></array>`,
		`<key>WorkingDirectory</key><string>/opt/xallet</string>`,
		`<key>XALLET_DATA_ROOT</key><string>/private/xallet-state</string>`,
		`<key>XALLET_IPC_ROOT</key><string>/private/xallet-ipc</string>`,
		`<key>RunAtLoad</key><true/>`,
		`<key>KeepAlive</key><true/>`,
	} {
		if !strings.Contains(string(content), fragment) {
			t.Fatalf("backend service missing %q", fragment)
		}
	}
}
