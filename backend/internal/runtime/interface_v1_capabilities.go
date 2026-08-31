package runtime

import (
	"errors"
	"sort"
	"strings"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

// V1Capabilities exposes only public capability projections to the HTTP
// Interface Package. The runtime retains inventory lookup and kernel
// resolution behind this facade method.
func (f serverInterfaceFacade) V1Capabilities() ([]httpinterface.V1Capability, error) {
	control, ok := f.server.routing()
	if !ok {
		return nil, errors.New("xallet control plane is unavailable")
	}
	values, _, err := f.server.publicV1Capabilities(control)
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values, err
}

// V1CapabilityExplanation resolves a public capability without giving the
// Interface Package access to runtime inventories or kernel candidates.
func (f serverInterfaceFacade) V1CapabilityExplanation(id string) (httpinterface.V1CapabilityExplanation, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1CapabilityExplanation{}, false, errors.New("xallet control plane is unavailable")
	}
	values, reasons, err := f.server.publicV1Capabilities(control)
	if err != nil {
		return httpinterface.V1CapabilityExplanation{}, false, err
	}
	for _, value := range values {
		if value.ID != id {
			continue
		}
		trail, err := f.server.resolveV1Capability(control, value)
		if err != nil {
			return httpinterface.V1CapabilityExplanation{}, false, err
		}
		return httpinterface.V1CapabilityExplanation{
			Capability: value, Reasons: reasons[value.ID], Resolution: v1CapabilityResolutionFromKernel(trail),
		}, true, nil
	}
	return httpinterface.V1CapabilityExplanation{}, false, nil
}

func isProductSoftwarePackage(pkg HostRuntimePackage) bool {
	return len(pkg.Roles) > 0
}

func (s *Server) publicV1Capabilities(control *ControlPlane) ([]V1Capability, map[string][]V1CapabilityReason, error) {
	inventories, err := s.visibleV1Inventories(control)
	if err != nil {
		return nil, nil, err
	}
	values := []V1Capability{}
	reasons := map[string][]V1CapabilityReason{}
	for _, manifest := range s.activePluginManifests() {
		value := v1CapabilityFromPlugin(manifest)
		values = append(values, value)
		for _, role := range manifest.EffectiveRoles() {
			reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
				Type: "composition", Message: "Package is selected by the active composition", PackageID: manifest.ID,
				Role: string(role), Status: value.Status,
			})
		}
	}
	for _, inventory := range inventories {
		for _, pkg := range inventory.Packages {
			if packageHasRole(pkg, PackageRoleOrganizer) && pkg.SourceKind == "virtualization" {
				value := v1CapabilityFromVirtualizerPackage(pkg, inventory.NodeID)
				values = append(values, value)
				reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
					Type: "observation", Message: capabilityObservationReason(value.Status, "Organizer Package was observed on this Computer"), PackageID: pkg.ID,
					ComputerID: inventory.NodeID, Role: string(PackageRoleOrganizer), Status: value.Status,
				})
			}
		}
		for _, engine := range inventory.Engines {
			value := v1CapabilityFromEngine(engine, inventory.NodeID)
			values = append(values, value)
			reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
				Type: "observation", Message: capabilityObservationReason(value.Status, "Container runtime was observed on this Computer"), ComputerID: inventory.NodeID,
				Status: value.Status,
			})
		}
		for _, pkg := range inventory.Packages {
			if !isProductSoftwarePackage(pkg) {
				continue
			}
			value := v1CapabilityFromPackage(pkg, inventory.NodeID)
			values = append(values, value)
			reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
				Type: "observation", Message: capabilityObservationReason(value.Status, "Package was observed on this Computer"), PackageID: pkg.ID,
				ComputerID: inventory.NodeID, Status: value.Status,
			})
		}
	}
	return values, reasons, nil
}

func (s *Server) resolveV1Capability(control *ControlPlane, value V1Capability) (packagekernel.ResolutionTrail, error) {
	if control == nil {
		return packagekernel.ResolutionTrail{}, errors.New("xallet control plane is unavailable")
	}
	candidates := []packagekernel.ResolutionCandidate{}
	for _, manifest := range s.activePluginManifests() {
		if value.ID != "plugin:"+manifest.ID {
			continue
		}
		roles := make([]packageprotocol.Role, 0, len(manifest.EffectiveRoles()))
		for _, role := range manifest.EffectiveRoles() {
			roles = append(roles, packageprotocol.Role(role))
		}
		candidates = append(candidates, packagekernel.ResolutionCandidate{
			PackageID: manifest.ID, PackageRoles: roles,
			Capabilities: uniqueSortedStrings(append(append([]string(nil), manifest.Capabilities...), value.ID)), Status: "available",
		})
	}
	inventories, err := s.visibleV1Inventories(control)
	if err != nil {
		return packagekernel.ResolutionTrail{}, err
	}
	for _, inventory := range inventories {
		for _, pkg := range inventory.Packages {
			if !v1CapabilityMatchesPackage(value.ID, pkg, inventory.NodeID) {
				continue
			}
			managerID, builderID, containerID, workerID := resolutionPackageChain(inventory, pkg)
			candidates = append(candidates, packagekernel.ResolutionCandidate{
				PackageID: pkg.ID, PackageRoles: packageRoles(pkg), NodeID: inventory.NodeID,
				ManagerPackageID: managerID, BuilderPackageID: builderID, ContainerID: containerID, WorkerID: workerID,
				Capabilities: uniqueSortedStrings(append(append([]string(nil), pkg.Capabilities...), value.ID)), Status: pkg.Status,
				Trust: observedPackageTrust(pkg),
			})
		}
	}
	return packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: value.ID, Capability: value.ID, NodeID: value.ComputerID,
	}, candidates)
}

func (s *Server) visibleV1Inventories(control *ControlPlane) ([]HostRuntimeInventory, error) {
	inventories, err := control.ListHostRuntimeInventories()
	if err != nil {
		return nil, err
	}
	entity, entityErr := control.GetEntity()
	if entityErr != nil && !errors.Is(entityErr, ErrControlPlaneNotConfigured) {
		return nil, entityErr
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	visible := make([]HostRuntimeInventory, 0, len(inventories))
	for _, inventory := range inventories {
		if entityErr == nil && inventory.EntityID == entity.ID {
			visible = append(visible, inventory)
		}
		if errors.Is(entityErr, ErrControlPlaneNotConfigured) && inventory.EntityID == "" && inventory.NodeID == identity.NodeID {
			visible = append(visible, inventory)
		}
	}
	return visible, nil
}

func v1CapabilityMatchesPackage(capabilityID string, pkg HostRuntimePackage, nodeID string) bool {
	for _, prefix := range []string{"package:", "organizer:"} {
		if !strings.HasPrefix(capabilityID, prefix) {
			continue
		}
		packageID, capabilityNode, ok := splitScopedCapabilityID(capabilityID, prefix)
		return ok && packageID == pkg.ID && capabilityNode == nodeID
	}
	if strings.HasPrefix(capabilityID, "runtime:") {
		engineID, capabilityNode, ok := splitScopedCapabilityID(capabilityID, "runtime:")
		return ok && capabilityNode == nodeID && string(pkg.RuntimeID) == engineID
	}
	return false
}

func splitScopedCapabilityID(value, prefix string) (string, string, bool) {
	raw := strings.TrimPrefix(value, prefix)
	separator := strings.LastIndex(raw, ":")
	if separator <= 0 || separator == len(raw)-1 {
		return "", "", false
	}
	return raw[:separator], raw[separator+1:], true
}

func packageRoles(pkg HostRuntimePackage) []packageprotocol.Role {
	roles := make([]packageprotocol.Role, 0, len(pkg.Roles))
	for _, role := range pkg.Roles {
		roles = append(roles, packageprotocol.Role(role))
	}
	return roles
}

func observedPackageTrust(pkg HostRuntimePackage) string {
	if strings.EqualFold(strings.TrimSpace(pkg.Ownership), "untrusted") {
		return "untrusted"
	}
	return ""
}

func resolutionPackageChain(inventory HostRuntimeInventory, pkg HostRuntimePackage) (managerID, builderID, containerID, workerID string) {
	if packageHasRole(pkg, PackageRoleManager) {
		managerID = pkg.ID
	}
	if packageHasRole(pkg, PackageRoleBuilder) {
		builderID = pkg.ID
	}
	managerID = firstNonEmpty(managerID, pkg.InstalledBy)
	for _, worker := range inventory.Workers {
		if worker.PackageID != pkg.ID {
			continue
		}
		workerID = worker.ID
		containerID = worker.ContainerID
		builderID = firstNonEmpty(builderID, worker.BuilderPackageID)
		managerID = firstNonEmpty(managerID, worker.ManagerPackageID)
		break
	}
	for _, relation := range inventory.Relations {
		if relation.Kind == packageRelationHosts && relation.To == pkg.ID {
			builderID = firstNonEmpty(builderID, relation.From)
		}
	}
	if builderID != "" && managerID == "" {
		for _, relation := range inventory.Relations {
			if relation.Kind == packageRelationHosts && relation.To == builderID {
				managerID = relation.From
				break
			}
		}
	}
	return managerID, builderID, containerID, workerID
}

func v1CapabilityResolutionFromKernel(trail packagekernel.ResolutionTrail) V1CapabilityResolution {
	steps := make([]V1ResolutionStep, 0, len(trail.Steps))
	for _, step := range trail.Steps {
		steps = append(steps, V1ResolutionStep{Kind: string(step.Kind), ID: step.ID, Role: string(step.Role), Status: step.Status, Outcome: step.Outcome, Message: step.Message})
	}
	return V1CapabilityResolution{Status: string(trail.Status), SelectedPackageID: trail.SelectedPackageID, SelectedNodeID: trail.SelectedNodeID, Steps: steps}
}

func v1CapabilityFromPlugin(plugin PluginManifest) V1Capability {
	kind := "plugin"
	title := plugin.Name
	if title == "" {
		title = plugin.ID
	}
	summary := "Xallet can use this registered extension when a Pocket needs it."
	for _, pluginKind := range plugin.Kinds {
		if pluginKind == "organizer" {
			kind = "organizer"
			summary = "This Organizer can apply a Pocket's desired outcome through its provider."
			break
		}
	}
	return V1Capability{ID: "plugin:" + plugin.ID, Kind: kind, Name: title, Status: "available", Title: title + " is available", Summary: summary, NextAction: "create_pocket", Capabilities: append([]string(nil), plugin.Capabilities...), UpdatedAt: time.Now().UTC()}
}

func v1CapabilityFromVirtualizerPackage(pkg HostRuntimePackage, computerID string) V1Capability {
	status := capabilityStatus(pkg.Status, "available")
	return V1Capability{
		ID: "organizer:" + pkg.ID + ":" + computerID, Kind: "organizer", Name: pkg.Name,
		Status: status, Title: pkg.Name + " is available",
		Summary:    capabilityStatusSummary(status, "This local Organizer can create and manage isolated Computers for a Pocket."),
		NextAction: "create_pocket", ComputerID: computerID,
		Capabilities: append([]string(nil), pkg.Capabilities...), UpdatedAt: pkg.ObservedAt,
	}
}

func v1CapabilityFromEngine(engine EngineInventory, computerID string) V1Capability {
	status, title, summary, action := "ready", "Container runtime ready", "Xallet can run container Pockets on this Computer.", "create_pocket"
	if !engine.Available {
		status, title, summary, action = "unavailable", "Container runtime unavailable", "Install or start this container runtime before using container Pockets.", "set_up_runtime"
	} else if !engineReadyForPlacement(engine) {
		status, title, summary, action = "needs_attention", "Container runtime needs attention", "This runtime was found but is not ready for new work.", "check_computer"
	}
	return V1Capability{ID: "runtime:" + string(engine.EngineID) + ":" + computerID, Kind: "runtime", Name: string(engine.EngineID), Status: status, Title: title, Summary: summary, NextAction: action, ComputerID: computerID, Capabilities: append([]string(nil), engine.Capabilities...), UpdatedAt: engine.ObservedAt}
}

func v1CapabilityFromPackage(pkg HostRuntimePackage, computerID string) V1Capability {
	title, summary, action := pkg.Name+" is available", "Xallet can use this Package when a Pocket needs it.", "create_pocket"
	if containsStringValue(pkg.Capabilities, "oci.containers") {
		title = pkg.Name + " Package is installed"
		summary = "Xallet detected this Container Manager Package. Its OCI runtime service readiness is reported separately."
		action = "check_computer"
	}
	status := capabilityStatus(pkg.Status, "ready")
	if containsStringValue(pkg.Capabilities, "oci.containers") && (status == "available" || status == "ready") {
		status = "installed"
	}
	return V1Capability{ID: "package:" + pkg.ID + ":" + computerID, Kind: "package", Name: pkg.Name, Status: status, Title: title, Summary: capabilityStatusSummary(status, summary), NextAction: action, ComputerID: computerID, Capabilities: append([]string(nil), pkg.Capabilities...), UpdatedAt: pkg.ObservedAt}
}

func capabilityStatus(value, fallback string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return fallback
	}
	return value
}

func capabilityStatusSummary(status, readySummary string) string {
	switch status {
	case "blocked":
		return "This Package was observed but is currently blocked."
	case "approval-required", "approval_required":
		return "This Package was observed but needs approval before it can be used."
	case "failed", "unavailable":
		return "This Package was observed but is not currently available."
	default:
		return readySummary
	}
}

func capabilityObservationReason(status, readyReason string) string {
	switch status {
	case "blocked":
		return "Package was observed on this Computer but is blocked"
	case "approval-required", "approval_required":
		return "Package was observed on this Computer but requires approval"
	case "failed", "unavailable":
		return "Package was observed on this Computer but is unavailable"
	default:
		return readyReason
	}
}
