package runtime

import (
	"strings"
	"testing"
	"time"
)

func TestComputerHealthDistinguishesInstalledOCIManagerFromReadyRuntime(t *testing.T) {
	now := time.Date(2026, time.August, 31, 8, 0, 0, 0, time.UTC)
	inventory := HostRuntimeInventory{
		ObservedAt: now,
		Packages: []HostRuntimePackage{{
			ID: "package:oci/docker", Name: "Docker", Roles: []PackageRole{PackageRoleManager, PackageRoleBuilder},
			RuntimeID: EngineDocker, Status: "available", Capabilities: []string{"image.oci", "oci.containers"}, ObservedAt: now,
		}},
		Engines: []EngineInventory{{
			EngineID: EngineDocker, Available: false, Health: "unavailable", Error: "runtime connection is unavailable", ObservedAt: now,
		}},
	}

	health := summarizeComputerHealth(inventory, now)
	if health.PlacementReady || health.AvailableRuntimeCount != 0 || health.ReadyRuntimeCount != 0 {
		t.Fatalf("installed Package must not make an unavailable runtime placement-ready: %+v", health)
	}
	if got := strings.Join(health.PlacementReasons, " "); !strings.Contains(got, "Packages are installed") || !strings.Contains(got, "runtime service is ready") {
		t.Fatalf("placement reason does not distinguish Package installation from runtime readiness: %q", got)
	}
}

func TestV1OCIPackageCapabilityDoesNotClaimRuntimeReadiness(t *testing.T) {
	now := time.Date(2026, time.August, 31, 8, 0, 0, 0, time.UTC)
	capability := v1CapabilityFromPackage(HostRuntimePackage{
		ID: "package:oci/docker", Name: "Docker", Roles: []PackageRole{PackageRoleManager, PackageRoleBuilder},
		RuntimeID: EngineDocker, Status: "available", Capabilities: []string{"image.oci", "oci.containers"}, ObservedAt: now,
	}, "computer-main")

	if capability.Status != "installed" || capability.NextAction != "check_computer" {
		t.Fatalf("OCI Package capability = %+v", capability)
	}
	if !strings.Contains(capability.Title, "Package is installed") || !strings.Contains(capability.Summary, "readiness is reported separately") {
		t.Fatalf("OCI Package capability claims runtime readiness: %+v", capability)
	}
}
