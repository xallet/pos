//go:build !windows

package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestShortIPCRootSupportsLongStatePath(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), strings.Repeat("long-state-", 14), ".xallet", "state.json")
	catalog := NewCatalog(nil)
	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	ipcRoot, err := os.MkdirTemp("/tmp", "xs-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ipcRoot)
	supervisor := NewSupervisorWithIPCRoot(t.TempDir(), ipcRoot, HostDesktop, store, nil)
	server := NewServer(HostDesktop, catalog, store, supervisor)
	if err := server.StartInterfaceFacade(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer server.StopInterfaceFacade(context.Background())
	endpoint, err := packageIPCEndpoint(ipcRoot, "interface-facade")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(endpoint); err != nil {
		t.Fatal("short socket missing")
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatal("durable state not retained at configured long path")
	}
}

func TestPackageIPCUsesInstanceDataRoot(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "xi-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	source := filepath.Join(root, "install")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "driver"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var endpoints []string
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, instance := range []string{"a", "b"} {
		data := filepath.Join(root, instance)
		catalog := NewCatalog(nil)
		store := NewStore(HostDesktop, catalog)
		s := NewSupervisorWithIPCRoot(source, data, HostDesktop, store, nil)
		manifest := PluginManifest{ID: "test-interface", Version: "1", Protocol: pluginprotocol.Version, Transport: "ipc", Executable: "driver", Kinds: []pluginprotocol.Kind{pluginprotocol.KindInterface}}
		if err := s.ConfigurePlugins(ctx, source, []PluginManifest{manifest}); err != nil {
			t.Fatal(err)
		}
		entry, ok := s.plugins.Get(manifest.ID)
		if !ok {
			t.Fatal("Package not configured")
		}
		p := entry.(*ProcessPlugin)
		defer p.Stop(context.Background())
		want, err := packageIPCEndpointName(data, manifest.ID, "darwin")
		if err != nil {
			t.Fatal(err)
		}
		if p.endpoint != want || p.root != source || p.executable != filepath.Join(source, "driver") {
			t.Fatal("instance IPC and installation resolution were not separated")
		}
		facade, err := packageIPCEndpointName(data, "interface-facade", "darwin")
		if err != nil {
			t.Fatal(err)
		}
		if p.environment["XALLET_INTERFACE_FACADE_ENDPOINT"] != facade {
			t.Fatal("Package callback crosses instance boundary")
		}
		server := NewServer(HostDesktop, catalog, store, s)
		if err := server.StartInterfaceFacade(ctx); err != nil {
			t.Fatal(err)
		}
		defer server.StopInterfaceFacade(context.Background())
		if _, err := os.Stat(facade); err != nil {
			t.Fatal("facade not listening in instance directory")
		}
		endpoints = append(endpoints, p.endpoint)
	}
	if endpoints[0] == endpoints[1] {
		t.Fatal("instances share endpoint")
	}
	if _, err := os.Stat(filepath.Join(source, ".xallet", "ipc")); !os.IsNotExist(err) {
		t.Fatal("IPC mutated installation directory")
	}
}
