package packageprobe

import (
	"errors"
	"testing"
)

func TestProbeObservesConfiguredPackagesAndRelationships(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{{
			PackageID: "package:manager/example", Name: "Example Manager", Kind: "manager", SourceKind: "application",
			Roles: []string{"manager"}, Capabilities: []string{"example.runtime"}, Paths: []string{"example"},
			RelatedPackages: []PackageDefinition{{
				PackageID: "package:builder/example-engine", Name: "Example Engine", Kind: "engine", SourceKind: "runtime",
				Roles: []string{"builder"}, Capabilities: []string{"runtime.example"},
			}},
			Relationships: []RelationshipDefinition{{Kind: "hosts", Target: "package:builder/example-engine", Evidence: []string{"registry"}, Confidence: "high"}},
		}},
		LookPath: func(path string) (string, error) {
			if path == "example" {
				return "/usr/local/bin/example", nil
			}
			return "", errors.New("not found")
		},
	})
	observation := probe.Observe()
	if len(observation.Packages) != 2 || len(observation.Relations) != 1 {
		t.Fatalf("unexpected observation: %+v", observation)
	}
	if observation.Packages[0].ID != "package:builder/example-engine" || observation.Packages[1].ID != "package:manager/example" {
		t.Fatalf("packages were not sorted: %+v", observation.Packages)
	}
	if observation.Relations[0].Kind != "hosts" || observation.Relations[0].From != "package:manager/example" {
		t.Fatalf("unexpected relationship: %+v", observation.Relations)
	}
}

func TestProbeDoesNotInferUndeclaredPackages(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{{
			PackageID: "package:manager/example", Name: "Example Manager", Roles: []string{"manager"}, Paths: []string{"example"},
		}},
		LookPath: func(string) (string, error) { return "/usr/local/bin/example", nil },
	})
	observation := probe.Observe()
	if len(observation.Packages) != 1 || observation.Packages[0].ID != "package:manager/example" {
		t.Fatalf("observer inferred undeclared software: %+v", observation.Packages)
	}
}

func TestCandidateRejectsUnknownRelationshipTarget(t *testing.T) {
	err := (Candidate{
		PackageID: "package:example", Name: "Example", Roles: []string{"manager"}, Paths: []string{"example"},
		Relationships: []RelationshipDefinition{{Kind: "hosts", Target: "package:missing"}},
	}).Validate()
	if err == nil {
		t.Fatal("expected undeclared relationship target to be rejected")
	}
}
