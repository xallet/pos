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
	contents := "#!/bin/sh\nprintf '%s\\n' '{\"protocol\":\"xallet.adapter.v1\",\"requestId\":\"cloud-load:deploy\",\"ok\":true,\"result\":{\"status\":\"accepted\",\"message\":\"component deployed\"}}'\n"
	if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
		t.Fatalf("write adapter helper: %v", err)
	}

	component := NewProcessVirtualizerComponent("cloudflare", script, nil, nil, root)
	result, err := component.Deploy(context.Background(), Manifest{ID: "cloud-load", ServiceID: "worker"}, &Driver{
		Kind: DriverDeployCommand, Provider: "cloudflare", Project: "demo-worker",
	})
	if err != nil {
		t.Fatalf("run adapter component: %v", err)
	}
	if result.Status != "accepted" || result.Message != "component deployed" {
		t.Fatalf("unexpected component result: %+v", result)
	}

	if _, ok := interface{}(component).(VirtualizerComponent); !ok {
		t.Fatal("process component does not implement VirtualizerComponent")
	}
}
