package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestSelectedPackageScopeRejectsBeforeProcessExecution(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "probe.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf called > \"$MARKER\"\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dimension := range []string{"kind", "capability", "surface", "secret reference"} {
		t.Run(dimension, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "invoked")
			descriptor := pluginprotocol.Descriptor{ID: "scope", Version: "1", Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.OperationApply}, Surfaces: []pluginprotocol.Surface{pluginprotocol.SurfaceAction}}
			invocation := PluginInvocation{Kind: pluginprotocol.KindOrganizer, Operation: pluginprotocol.OperationApply}
			switch dimension {
			case "kind":
				invocation.Kind = pluginprotocol.KindWorker
			case "capability":
				invocation.Operation = pluginprotocol.OperationRemove
			case "surface":
				descriptor.Surfaces = []pluginprotocol.Surface{pluginprotocol.SurfaceObservation}
			case "secret reference":
				invocation.SecretRefs = []packageprotocol.SecretReference{{Name: "token", Capability: "provider.access"}}
			}
			p := NewProcessPluginWithDescriptor("scope", script, nil, map[string]string{"MARKER": marker}, root, descriptor)
			_, err := p.Invoke(context.Background(), invocation)
			if err == nil || !strings.Contains(err.Error(), "selected Package") || !strings.Contains(err.Error(), dimension) {
				t.Fatalf("scope error: %v", err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("process ran before scope check: %v", err)
			}
		})
	}
}
