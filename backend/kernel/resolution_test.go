package kernel

import (
	"testing"

	"github.com/akive/xallet/backend/protocol"
)

func TestResolveCapabilitySelectsEligiblePackageAndGraphChain(t *testing.T) {
	trail, err := ResolveCapability(CapabilityResolutionRequest{ID: "request:site", Capability: "container.create", NodeID: "node:main"}, []ResolutionCandidate{
		{PackageID: "package:oci/blocked", NodeID: "node:main", PackageRoles: []protocol.Role{protocol.RoleManager}, Capabilities: []string{"container.create"}, Status: "blocked"},
		{PackageID: "package:oci/docker", NodeID: "node:main", PackageRoles: []protocol.Role{protocol.RoleManager, protocol.RoleBuilder}, ManagerPackageID: "package:oci/docker", BuilderPackageID: "package:oci/docker", ContainerID: "container:site", WorkerID: "worker:site", Capabilities: []string{"container.create"}, Status: "available"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if trail.Status != ResolutionResolved || trail.SelectedPackageID != "package:oci/docker" || trail.SelectedNodeID != "node:main" {
		t.Fatalf("unexpected trail selection: %+v", trail)
	}
	if len(trail.Steps) != 8 {
		t.Fatalf("expected request plus rejected and selected graph steps, got %+v", trail.Steps)
	}
	if trail.Steps[1].Outcome != "rejected" || trail.Steps[len(trail.Steps)-1].Kind != ResolutionStepWorker {
		t.Fatalf("expected rejection and Worker trail steps: %+v", trail.Steps)
	}
}

func TestResolveCapabilityReportsBlockedAndUntrustedCandidates(t *testing.T) {
	trail, err := ResolveCapability(CapabilityResolutionRequest{Capability: "browser.tabs"}, []ResolutionCandidate{
		{PackageID: "package:browser/untrusted", Capabilities: []string{"browser.tabs"}, Status: "available", Trust: "untrusted"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if trail.Status != ResolutionBlocked || trail.SelectedPackageID != "" || len(trail.Steps) != 2 {
		t.Fatalf("unexpected blocked trail: %+v", trail)
	}
	if trail.Steps[1].Message != "Package is untrusted" {
		t.Fatalf("unexpected rejection reason: %+v", trail.Steps[1])
	}
}

func TestResolveCapabilityRequiresCapability(t *testing.T) {
	if _, err := ResolveCapability(CapabilityResolutionRequest{}, nil); err == nil {
		t.Fatal("expected missing capability error")
	}
}

func TestResolveCapabilityHonorsAuthoritySuppliedPriority(t *testing.T) {
	trail, err := ResolveCapability(CapabilityResolutionRequest{ID: "placement:site", Capability: "container.create"}, []ResolutionCandidate{
		{PackageID: "package:oci/docker", NodeID: "node:busy", Priority: 1, Capabilities: []string{"container.create"}},
		{PackageID: "package:oci/podman", NodeID: "node:ready", Priority: 2, Capabilities: []string{"container.create"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if trail.Status != ResolutionResolved || trail.SelectedNodeID != "node:ready" {
		t.Fatalf("priority did not select the preferred Node: %+v", trail)
	}
}

func TestResolveCapabilityAppliesVersionRequirement(t *testing.T) {
	trail, err := ResolveCapability(CapabilityResolutionRequest{
		ID: "builder:python", Capability: "runtime.python", Version: ">=3.12",
	}, []ResolutionCandidate{
		{PackageID: "package:python/311", Version: "Python 3.11.9", Capabilities: []string{"runtime.python"}},
		{PackageID: "package:python/312", Version: "Python 3.12.2", Capabilities: []string{"runtime.python"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if trail.Status != ResolutionResolved || trail.SelectedPackageID != "package:python/312" {
		t.Fatalf("version requirement selected unexpected Package: %+v", trail)
	}
	if len(trail.Steps) != 3 || trail.Steps[1].Outcome != "rejected" {
		t.Fatalf("version rejection should remain explainable: %+v", trail.Steps)
	}
}

func TestVersionSatisfiesRejectsUnknownVersions(t *testing.T) {
	for _, test := range []struct {
		actual, constraint string
		want               bool
	}{
		{"Python 3.12.1", ">=3.12", true},
		{"v3.11", ">=3.12", false},
		{"release", "=3.12", false},
		{"3.12", "", true},
	} {
		if got := VersionSatisfies(test.actual, test.constraint); got != test.want {
			t.Fatalf("VersionSatisfies(%q, %q) = %v, want %v", test.actual, test.constraint, got, test.want)
		}
	}
}
