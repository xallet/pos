package installerprobe

import (
	"context"
	"errors"
	"testing"
)

type fakeRunner struct{}

func (fakeRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	if binary != "brew" {
		return nil, errors.New("not configured")
	}
	if len(args) == 1 && args[0] == "--version" {
		return []byte("Homebrew 4.4.0\n/private/path"), nil
	}
	return []byte("jq 1.7.1\nnode 22.0.0\n"), nil
}

func TestObserveNormalizesManagerInstallationsAndRelations(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{{ID: "homebrew", Name: "Homebrew", Binary: "brew", Capabilities: []string{"package.list", "package.install"}, ListArgs: []string{"list", "--versions"}, ListFormat: "whitespace"}},
		LookPath: func(binary string) (string, error) {
			if binary == "brew" {
				return "/private/path/brew", nil
			}
			return "", errors.New("not found")
		},
		Runner: fakeRunner{},
	})
	observation := probe.Observe(context.Background())
	if len(observation.Packages) != 1 || observation.Packages[0].ID != "package:manager/homebrew" || observation.Packages[0].Version != "Homebrew 4.4.0" {
		t.Fatalf("unexpected manager Packages: %+v", observation.Packages)
	}
	if len(observation.Installations) != 2 || observation.Installations[0].PackageID != "package:manager/homebrew" {
		t.Fatalf("unexpected installations: %+v", observation.Installations)
	}
	if len(observation.Relations) != 2 || observation.Relations[0].Kind != "provides" {
		t.Fatalf("unexpected relations: %+v", observation.Relations)
	}
}
