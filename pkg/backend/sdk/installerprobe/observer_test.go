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
	if observation.Packages[0].Kind != "installer" || observation.Packages[0].SourceKind != "installer" || len(observation.Packages[0].Roles) != 1 || observation.Packages[0].Roles[0] != "manager" {
		t.Fatalf("unexpected manager Package classification: %+v", observation.Packages[0])
	}
	if len(observation.Installations) != 2 || observation.Installations[0].PackageID != "package:manager/homebrew" {
		t.Fatalf("unexpected installations: %+v", observation.Installations)
	}
	if len(observation.Relations) != 2 || observation.Relations[0].Kind != "provides" {
		t.Fatalf("unexpected relations: %+v", observation.Relations)
	}
}

func TestDefaultCandidatesIncludeLanguagePackageManagers(t *testing.T) {
	byID := map[string]Candidate{}
	for _, candidate := range DefaultCandidates() {
		byID[candidate.ID] = candidate
	}
	for _, id := range []string{"npm", "pnpm", "yarn", "pip", "cargo", "gem", "composer"} {
		candidate, ok := byID[id]
		if !ok || candidate.Kind != "package-manager" || len(candidateBinaries(candidate)) == 0 || len(candidate.ListArgs) == 0 {
			t.Fatalf("default language Manager candidate %q is incomplete: %+v", id, candidate)
		}
	}
}

func TestObserveUsesBinaryFallbackAndParsesLanguageManagerPackages(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{
			{ID: "pip", Name: "pip", Kind: "package-manager", Binary: "pip3", Binaries: []string{"pip"}, ListArgs: []string{"list", "--format=json"}, ListFormat: "pip-json"},
			{ID: "cargo", Name: "Cargo", Kind: "package-manager", Binary: "cargo", ListArgs: []string{"install", "--list"}, ListFormat: "cargo"},
		},
		LookPath: func(binary string) (string, error) {
			if binary == "pip" || binary == "cargo" {
				return "/private/" + binary, nil
			}
			return "", errors.New("not found")
		},
		Runner: commandRunnerFunc(func(_ context.Context, binary string, args ...string) ([]byte, error) {
			if binary == "pip" {
				return []byte(`[{"name":"requests","version":"2.32.0"}]`), nil
			}
			return []byte("ripgrep v14.1.0:\n    rg\n"), nil
		}),
	})
	observation := probe.Observe(context.Background())
	if len(observation.Packages) != 2 || observation.Packages[0].ID != "package:manager/cargo" || observation.Packages[1].ID != "package:manager/pip" {
		t.Fatalf("unexpected language Manager Packages: %+v", observation.Packages)
	}
	if len(observation.Installations) != 2 || observation.Installations[0].Name != "ripgrep" || observation.Installations[1].Name != "requests" {
		t.Fatalf("unexpected language Manager installations: %+v", observation.Installations)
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
