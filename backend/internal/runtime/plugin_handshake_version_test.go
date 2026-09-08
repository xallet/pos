package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestProcessPluginRequiresSelectedHandshakeVersion(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "version.sh")
	if err := os.WriteFile(script, []byte(`#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | sed -n 's/.*"requestId":"\([^"]*\)".*/\1/p')
printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"version-test\",\"version\":\"$FIXTURE_VERSION\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"organizer\"],\"capabilities\":[\"health\"]}}"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"1.0.0", "1.0.1", "1.0.0-beta", "1.0.0+different"} {
		t.Run(version, func(t *testing.T) {
			p := NewProcessPluginWithDescriptor("version-test", script, nil, map[string]string{"FIXTURE_VERSION": version}, root, pluginprotocol.Descriptor{ID: "version-test", Version: "1.0.0", Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth}})
			err := p.Start(context.Background())
			if version == "1.0.0" {
				if err != nil || !p.LifecycleState().Ready {
					t.Fatalf("matching version: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "version does not match") || p.LifecycleState().Ready {
				t.Fatalf("mismatched version admitted: %v", err)
			}
			if _, err := p.Invoke(context.Background(), PluginInvocation{Operation: pluginprotocol.OperationHealth}); err == nil || !strings.Contains(err.Error(), "version does not match") {
				t.Fatalf("invocation accepted mismatched version: %v", err)
			}
		})
	}
}
