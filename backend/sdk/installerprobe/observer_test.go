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

func TestObserveParsesNixProfileJSONWithoutStorePaths(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{{ID: "nix", Name: "Nix", Binary: "nix", Capabilities: []string{"package.list", "package.install"}, ListArgs: []string{"profile", "list", "--json"}, ListFormat: "nix-json"}},
		LookPath: func(binary string) (string, error) {
			if binary == "nix" {
				return "/private/bin/nix", nil
			}
			return "", errors.New("not found")
		},
		Runner: commandRunnerFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if len(args) == 1 && args[0] == "--version" {
				return []byte("nix (Nix) 2.34\n"), nil
			}
			return []byte(`{"elements":[{"active":true,"attrPath":"legacyPackages.x86_64-linux.jq","originalUrl":"flake:nixpkgs#jq","storePaths":["/nix/store/private-jq"]},{"active":false,"name":"old-jq","originalUrl":"flake:nixpkgs#old-jq"}]}`), nil
		}),
	})

	observation := probe.Observe(context.Background())
	if len(observation.Installations) != 1 {
		t.Fatalf("unexpected Nix installations: %+v", observation.Installations)
	}
	installation := observation.Installations[0]
	if installation.ID != "package:nix/jq" || installation.Name != "jq" || installation.Version != "flake:nixpkgs#jq" {
		t.Fatalf("unexpected Nix installation: %+v", installation)
	}
	if len(observation.Relations) != 1 || observation.Relations[0].To != installation.ID {
		t.Fatalf("unexpected Nix relationships: %+v", observation.Relations)
	}
}
