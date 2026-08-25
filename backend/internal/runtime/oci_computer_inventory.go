package runtime

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/akive/xallet/backend/protocol"
)

// computerOCIPackages describes each available OCI implementation as a
// Manager Package. Docker, Podman, and Apple Container create and supervise
// Containers; their engine identity remains an adapter detail on the Package.
func computerOCIPackages(engines []EngineInventory, observedAt time.Time) []HostRuntimePackage {
	packages := make([]HostRuntimePackage, 0, len(engines))
	for _, engine := range engines {
		if !engine.Available {
			continue
		}
		packageID := ociPackageID(engine.EngineID)
		packages = append(packages, HostRuntimePackage{
			Schema:       "xallet.runtime.package.v1",
			ID:           packageID,
			Name:         ociEngineName(engine.EngineID),
			Roles:        []PackageRole{PackageRoleManager, PackageRoleBuilder},
			SourceKind:   "engine",
			Version:      strings.TrimSpace(engine.Version),
			RuntimeID:    engine.EngineID,
			Capabilities: uniqueSortedStrings(append([]string{"oci.containers", "runtime.oci", "runtime.oci." + string(engine.EngineID)}, engine.Capabilities...)),
			Ownership:    "observed",
			Status:       "available",
			ObservedAt:   observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages
}

func ociPackageID(engine EngineID) string { return "package:oci/" + string(engine) }

func ociEngineName(engine EngineID) string {
	switch engine {
	case EngineDocker:
		return "Docker"
	case EnginePodman:
		return "Podman"
	case EngineAppleContainer:
		return "Apple Container"
	default:
		return string(engine)
	}
}

// ResolveLocalOCIContainerRuntime turns a planner-selected engine into the
// explicit Computer → OCI Manager Package execution trail for a container Item. The
// engine registry remains an adapter detail; a container is only eligible when
// that adapter is backed by the currently observed Computer graph.
func (c *ControlPlane) ResolveLocalOCIContainerRuntime(engine EngineID) (PocketContainerRuntime, error) {
	if strings.TrimSpace(string(engine)) == "" {
		return PocketContainerRuntime{}, fmt.Errorf("container engine is required")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return PocketContainerRuntime{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return PocketContainerRuntime{}, err
	}
	if !inventory.Computer.Health.InventoryFresh {
		return PocketContainerRuntime{}, errors.New("Computer inventory is stale; OCI runtime cannot be resolved")
	}
	return resolveOCIContainerRuntime(inventory, engine)
}

// ValidateLocalOCIResourceCapacity applies the same known-capacity boundary
// used for distributed placement to a locally materialized Container Item.
// Unknown capacity remains eligible; a known impossible request is blocked
// before an OCI engine receives a start command.
func (c *ControlPlane) ValidateLocalOCIResourceCapacity(resources ResourceSpec) error {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return err
	}
	if !inventory.Computer.Health.InventoryFresh {
		return errors.New("Computer inventory is stale; resource capacity cannot be resolved")
	}
	return validateComputerResourceCapacity(resources, inventory.Computer)
}

func resolveOCIContainerRuntime(inventory HostRuntimeInventory, engine EngineID) (PocketContainerRuntime, error) {
	var runtime EngineInventory
	found := false
	observedAt := inventory.ObservedAt
	for _, candidate := range inventory.Engines {
		if candidate.EngineID != engine {
			continue
		}
		runtime = candidate
		found = true
		if candidate.ObservedAt.After(observedAt) {
			observedAt = candidate.ObservedAt
		}
		break
	}
	if !found || !runtime.Available {
		return PocketContainerRuntime{}, fmt.Errorf("OCI engine %s is not available on this Computer", engine)
	}
	if !engineReadyForPlacement(runtime) {
		return PocketContainerRuntime{}, fmt.Errorf("OCI engine %s is not ready on this Computer: %s", engine, enginePlacementHealth(runtime))
	}
	packageID := ociPackageID(engine)
	var observedPackage HostRuntimePackage
	packageFound := false
	for _, pkg := range inventory.Computer.Packages {
		if pkg.ID != packageID || !packageHasRole(pkg, PackageRoleManager) || pkg.RuntimeID != engine || !containsStringValue(pkg.Capabilities, "oci.containers") {
			continue
		}
		packageFound = true
		observedPackage = pkg
		if pkg.ObservedAt.After(observedAt) {
			observedAt = pkg.ObservedAt
		}
		break
	}
	if !packageFound {
		return PocketContainerRuntime{}, fmt.Errorf("OCI Container Manager %s is unavailable on this Computer", packageID)
	}
	trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "container-runtime:" + string(engine), Capability: "oci.containers", PackageID: packageID, NodeID: inventory.NodeID,
	}, []packagekernel.ResolutionCandidate{{
		PackageID: packageID, PackageRoles: []protocol.Role{protocol.RoleManager, protocol.RoleBuilder},
		NodeID: inventory.NodeID, ManagerPackageID: packageID, BuilderPackageID: packageID,
		Capabilities: observedPackage.Capabilities, Status: observedPackage.Status, Trust: observedPackage.Ownership,
	}})
	if err != nil {
		return PocketContainerRuntime{}, fmt.Errorf("resolve OCI Container Manager %s: %w", packageID, err)
	}
	if trail.Status != packagekernel.ResolutionResolved {
		return PocketContainerRuntime{}, fmt.Errorf("OCI Container Manager %s cannot satisfy container execution", packageID)
	}
	return PocketContainerRuntime{
		Status:         "ready",
		Message:        "OCI Container Manager is available",
		ComputerNodeID: inventory.NodeID,
		PackageID:      packageID,
		EngineID:       engine,
		ObservedAt:     observedAt,
		Resolution:     trail,
	}, nil
}
