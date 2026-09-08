package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestPackageExitedBeforeIPCRemainsStoppable(t *testing.T) {
	root, err := os.MkdirTemp("", "xe-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	script := filepath.Join(root, "exit.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := NewPersistentProcessPluginWithDescriptor("early-exit", script, nil, nil, root, filepath.Join(root, "p.sock"), pluginprotocol.Descriptor{ID: "early-exit", Version: "1", Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth}})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := p.Start(ctx); err == nil {
		t.Fatal("early exit was accepted as ready")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- p.Stop(ctx) }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("stop exited child: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop lost the consumed child exit notification")
	}
	if p.LifecycleState().Status != PluginStatusStopped {
		t.Fatal("child not marked stopped")
	}
}
