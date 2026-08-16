package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestProcessVirtualizerComponentUsesVersionedStdioProtocol(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "adapter.sh")
	contents := "#!/bin/sh\nprintf '%s\\n' '{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"cloud-load:apply\",\"ok\":true,\"plugin\":{\"id\":\"cloudflare\",\"version\":\"0.1.0\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"virtualizer\"],\"capabilities\":[\"apply\",\"remove\"]},\"result\":{\"status\":\"accepted\",\"message\":\"plugin applied\"}}'\n"
	if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
		t.Fatalf("write adapter helper: %v", err)
	}

	component := NewProcessVirtualizerComponent("cloudflare", script, nil, nil, root)
	result, err := component.Apply(context.Background(), Manifest{ID: "cloud-load", ServiceID: "worker"}, &Driver{
		Kind: DriverDeployCommand, Provider: "cloudflare", Project: "demo-worker",
	})
	if err != nil {
		t.Fatalf("run adapter component: %v", err)
	}
	if result.Status != "accepted" || result.Message != "plugin applied" {
		t.Fatalf("unexpected component result: %+v", result)
	}

	if _, ok := interface{}(component).(VirtualizerComponent); !ok {
		t.Fatal("process component does not implement VirtualizerComponent")
	}
}
