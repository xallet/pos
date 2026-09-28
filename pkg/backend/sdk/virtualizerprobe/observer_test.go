package virtualizerprobe

import (
	"context"
	"errors"
	"testing"
)

type fakeRunner struct{}

func (fakeRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("QEMU emulator version 9.0.0\n/private/path"), nil
}

func TestObserveNormalizesVirtualizerPackage(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{{ID: "qemu", Name: "QEMU", Binary: "qemu-system-arm64", VersionArgs: []string{"--version"}, Capabilities: []string{"virtualization.qemu", "computer.guest.create"}}},
		LookPath: func(binary string) (string, error) {
			if binary == "qemu-system-arm64" {
				return "/private/path/qemu", nil
			}
			return "", errors.New("not found")
		},
		Runner: fakeRunner{},
	})
	observation := probe.Observe(context.Background())
	if len(observation.Packages) != 1 || observation.Packages[0].ID != "package:virtualization/qemu" || observation.Packages[0].Version != "QEMU emulator version 9.0.0" {
		t.Fatalf("unexpected virtualizer observation: %+v", observation.Packages)
	}
	if observation.Packages[0].Roles[0] != "organizer" || !observation.Packages[0].Ready {
		t.Fatalf("unexpected virtualizer role/readiness: %+v", observation.Packages[0])
	}
}
