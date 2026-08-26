package runtime

import (
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestRuntimeInstallerObservationTranslatesNormalizedSDKFacts(t *testing.T) {
	observedAt := time.Date(2026, time.August, 25, 12, 0, 0, 0, time.UTC)
	packages, installations, relations := runtimeInstallerObservation(pluginprotocol.Observation{
		Packages: []pluginprotocol.PackageObservation{{
			ID: "package:manager/homebrew", Name: "Homebrew", Kind: "installer", SourceKind: "installer", Roles: []string{"manager"}, Version: "4.4.0",
			Status: "available", Capabilities: []string{"package.list", "package.install"},
		}},
		Installations: []pluginprotocol.InstallationObservation{{
			ID: "package:homebrew/jq", PackageID: "package:manager/homebrew", Name: "jq", Version: "1.7.1", Status: "installed",
		}},
		Relations: []pluginprotocol.PackageRelationObservation{{
			From: "package:manager/homebrew", To: "package:homebrew/jq", Kind: packageRelationProvides,
			Evidence: []string{"manager.list"}, Confidence: "high",
		}},
	}, observedAt)

	if len(packages) != 1 || packages[0].Roles[0] != PackageRoleManager || packages[0].ObservedAt != observedAt {
		t.Fatalf("unexpected Manager Package translation: %+v", packages)
	}
	if packages[0].SourceKind != "installer" {
		t.Fatalf("Manager Package source kind was not preserved: %+v", packages[0])
	}
	if len(installations) != 1 || installations[0].PackageID != packageManagerPackageID("homebrew") || installations[0].ObservedAt != observedAt {
		t.Fatalf("unexpected installation translation: %+v", installations)
	}
	if len(relations) != 1 || relations[0].Kind != packageRelationProvides || relations[0].ObservedAt != observedAt {
		t.Fatalf("unexpected relation translation: %+v", relations)
	}
}
