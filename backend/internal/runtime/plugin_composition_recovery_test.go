package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recoveryFailurePackage struct {
	*recordingLifecyclePackage
	startErr, stopErr error
	starts            int
}

func (p *recoveryFailurePackage) Start(context.Context) error {
	p.starts++
	return p.startErr
}

func (p *recoveryFailurePackage) Stop(context.Context) error {
	p.stopCall++
	return p.stopErr
}

func TestCompositionRecoveryDoesNotReplaceProcessThatCannotStop(t *testing.T) {
	s := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	original := &recoveryFailurePackage{recordingLifecyclePackage: &recordingLifecyclePackage{IDValue: "same"}}
	current := &recoveryFailurePackage{recordingLifecyclePackage: &recordingLifecyclePackage{IDValue: "same"}, stopErr: errors.New("private provider diagnostic")}
	s.SetPlugin(current)
	err := s.restorePluginCompositionLocked(context.Background(), nil, map[string]Plugin{"same": original}, map[string]bool{"same": true}, map[string]bool{"same": true})
	if err == nil || !strings.Contains(err.Error(), "could not stop") || strings.Contains(err.Error(), "private") {
		t.Fatalf("unsafe/missing failure: %v", err)
	}
	retained, _ := s.plugins.Get("same")
	if retained != current || original.starts != 0 {
		t.Fatal("started replacement on an occupied endpoint")
	}
}

func TestCompositionRecoveryReportsFailedOriginalRestart(t *testing.T) {
	s := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	original := &recoveryFailurePackage{recordingLifecyclePackage: &recordingLifecyclePackage{IDValue: "same"}, startErr: errors.New("private provider diagnostic")}
	err := s.restorePluginCompositionLocked(context.Background(), nil, map[string]Plugin{"same": original}, map[string]bool{"same": true}, map[string]bool{"same": true})
	if err == nil || !strings.Contains(err.Error(), "could not restart") || strings.Contains(err.Error(), "private") {
		t.Fatalf("unsafe/missing failure: %v", err)
	}
	if original.starts != 1 {
		t.Fatalf("restart attempts: %d", original.starts)
	}
}

func TestFailedCompositionRestoresOldPackageAndRemovesNewPackage(t *testing.T) {
	root := t.TempDir()
	good := filepath.Join(root, "good.sh")
	bad := filepath.Join(root, "bad.sh")
	if err := os.WriteFile(good, []byte(`#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | sed -n 's/.*"requestId":"\([^"]*\)".*/\1/p')
printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"$XALLET_PACKAGE_ID\",\"version\":\"$XALLET_PACKAGE_VERSION\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"organizer\"],\"capabilities\":[\"health\"]}}"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := NewSupervisor(root, HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	old := &recordingLifecyclePackage{IDValue: "old"}
	s.SetPlugin(old)
	prior := PluginManifest{ID: "old", Version: "0.1.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth}}
	s.activePluginManifests = map[string]PluginManifest{"old": prior}
	added := prior
	added.ID = "added"
	added.Executable = good
	replacement := prior
	replacement.Version = "0.2.0"
	replacement.Executable = bad
	if err := s.ApplyPluginComposition(context.Background(), []PluginManifest{added, replacement}); err == nil {
		t.Fatal("failed startup accepted")
	}
	current, found := s.plugins.Get("old")
	if !found || current != old || old.stopCall != 1 {
		t.Fatalf("old Package not restored: %T stops=%d", current, old.stopCall)
	}
	if _, found := s.plugins.Get("added"); found {
		t.Fatal("new Package survived rollback")
	}
	active := s.ActivePluginManifests()
	if len(active) != 1 || active[0].ID != "old" || active[0].Version != "0.1.0" {
		t.Fatalf("active selection changed: %+v", active)
	}
}

func TestInitialPackageConfigurationRetainsFailedProvider(t *testing.T) {
	root := t.TempDir()
	bad := filepath.Join(root, "bad.sh")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := NewSupervisor(root, HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	manifest := PluginManifest{ID: "bad", Version: "1", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth}, Executable: bad}
	if err := s.ConfigurePlugins(context.Background(), root, []PluginManifest{manifest}); err != nil {
		t.Fatalf("bootstrap rejected unavailable provider: %v", err)
	}
	states := s.PluginLifecycleStates()
	if len(states) != 1 || states[0].Status != PluginStatusFailed {
		t.Fatalf("missing failure projection: %+v", states)
	}
}
