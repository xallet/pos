package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeLeasePublishesDescriptorAndPreventsDuplicate(t *testing.T) {
	root := t.TempDir()
	lease, err := AcquireRuntimeLease(root, "127.0.0.1:8090", filepath.Join(root, ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("acquire runtime lease: %v", err)
	}
	defer lease.Close()

	payload, err := os.ReadFile(RuntimeDescriptorPath(root))
	if err != nil {
		t.Fatalf("read runtime descriptor: %v", err)
	}
	var descriptor RuntimeDescriptor
	if err := json.Unmarshal(payload, &descriptor); err != nil {
		t.Fatalf("decode runtime descriptor: %v", err)
	}
	if descriptor.Protocol != RuntimeProtocol || descriptor.Service != "xalletd" || descriptor.PID == 0 {
		t.Fatalf("unexpected runtime descriptor: %#v", descriptor)
	}

	if _, err := AcquireRuntimeLease(root, "127.0.0.1:8090", descriptor.StatePath); err == nil {
		t.Fatal("expected a second daemon to be rejected")
	}
	if err := lease.Close(); err != nil {
		t.Fatalf("close runtime lease: %v", err)
	}
	if _, err := os.Stat(RuntimeDescriptorPath(root)); !os.IsNotExist(err) {
		t.Fatalf("runtime descriptor still exists after close: %v", err)
	}
}
