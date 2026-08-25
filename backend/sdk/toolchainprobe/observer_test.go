package toolchainprobe

import (
	"context"
	"errors"
	"testing"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

type fakeRunner struct {
	output []byte
}

func (r fakeRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return r.output, nil
}

func TestObserveNormalizesBuilderPackageWithoutRawOutput(t *testing.T) {
	probe := New(Config{
		Candidates: []builderprotocol.Candidate{{ID: "go", Name: "Go", Kind: "toolchain", Commands: []string{"go"}, VersionArgs: []string{"version"}, Capabilities: []string{"build.go"}}},
		LookPath: func(command string) (string, error) {
			if command == "go" {
				return "/private/path/go", nil
			}
			return "", errors.New("not found")
		},
		Runner: fakeRunner{output: []byte("go version go1.24.0 darwin/arm64\n/private/path")},
	})
	packages := probe.Observe(context.Background())
	if len(packages) != 1 || packages[0].ID != "package:toolchain/go" || packages[0].Version != "go version go1.24.0 darwin/arm64" {
		t.Fatalf("unexpected normalized Builder Package: %+v", packages)
	}
	if !packages[0].Ready || packages[0].Status != "ready" || packages[0].Health != "healthy" {
		t.Fatalf("unexpected Builder Package readiness: %+v", packages[0])
	}
}
