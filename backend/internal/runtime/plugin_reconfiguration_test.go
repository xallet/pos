package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestSameVersionPackageConfigurationReplacement(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "package.sh")
	if err := os.WriteFile(script, []byte(`#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | sed -n 's/.*"requestId":"\([^"]*\)".*/\1/p')
printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"xallet.io/current\",\"version\":\"0.1.0\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"organizer\"],\"capabilities\":[\"health\"]}}"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	s := NewSupervisor(root, HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	old := &recordingLifecyclePackage{IDValue: "xallet.io/current"}
	s.SetPlugin(old)
	manifest := PluginManifest{ID: old.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth},
		Driver: "test", Executable: script, Config: json.RawMessage(`{"mode":"old"}`)}
	s.activePluginManifests = map[string]PluginManifest{old.ID(): manifest}
	manifest.Config = json.RawMessage(`{"mode":"new"}`)
	unavailable := manifest
	unavailable.Executable = filepath.Join(root, "missing")
	if err := s.ApplyPluginComposition(context.Background(), []PluginManifest{unavailable}); err == nil {
		t.Fatal("unavailable replacement accepted")
	}
	if current, _ := s.plugins.Get(old.ID()); current != old || old.stopCall != 0 {
		t.Fatal("unavailable artifact displaced current Package")
	}
	if err := s.ApplyPluginComposition(context.Background(), []PluginManifest{manifest}); err != nil {
		t.Fatal(err)
	}
	current, _ := s.plugins.Get(old.ID())
	process, ok := current.(*ProcessPlugin)
	if !ok || old.stopCall != 1 || process.environment["XALLET_PACKAGE_CONFIG"] != string(manifest.Config) || !process.LifecycleState().Ready {
		t.Fatalf("replacement: %T, stops=%d", current, old.stopCall)
	}
	manifest.Config = json.RawMessage(`{ "mode" : "new" }`)
	if err := s.ApplyPluginComposition(context.Background(), []PluginManifest{manifest}); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := s.plugins.Get(old.ID())
	if unchanged != current {
		t.Fatal("formatting-only update restarted Package")
	}
}

func TestPluginActivationComparisonPreservesExactConfig(t *testing.T) {
	a := PluginManifest{Config: json.RawMessage(`{"n":9007199254740992,"args":["a","b"]}`)}
	b := PluginManifest{Config: json.RawMessage(`{ "args": ["a","b"], "n":9007199254740992 }`)}
	if !samePluginActivation(a, b) {
		t.Fatal("object ordering changed activation")
	}
	b.Config = json.RawMessage(`{"n":9007199254740993,"args":["a","b"]}`)
	if samePluginActivation(a, b) {
		t.Fatal("large integer change was lost")
	}
}
