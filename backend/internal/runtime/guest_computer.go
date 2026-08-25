package runtime

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

type GuestComputerBindingInput struct {
	HostNodeID string `json:"hostNodeId"`
}

func hasCapabilityPrefix(values []string, prefix string) bool {
	for _, value := range values {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

// ResolveLocalVirtualizerRuntime verifies that a requested hypervisor is
// backed by an observed virtualizer Organizer Package.
func (c *ControlPlane) ResolveLocalVirtualizerRuntime(hypervisor VMHypervisor) (PocketVirtualizerRuntime, error) {
	id := strings.ToLower(strings.TrimSpace(string(hypervisor)))
	if id == "" {
		return PocketVirtualizerRuntime{}, errors.New("virtualizer hypervisor is required")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return PocketVirtualizerRuntime{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return PocketVirtualizerRuntime{}, err
	}
	if !inventory.Computer.Health.InventoryFresh {
		return PocketVirtualizerRuntime{}, errors.New("Computer inventory is stale; virtualizer runtime cannot be resolved")
	}
	packageID := virtualizerPackageID(id)
	observedAt := inventory.ObservedAt
	var observedPackage HostRuntimePackage
	packageFound := false
	for _, pkg := range inventory.Computer.Packages {
		if pkg.ID != packageID || pkg.SourceKind != "virtualization" || !packageHasRole(pkg, PackageRoleOrganizer) || !containsStringValue(pkg.Capabilities, "virtualization."+id) {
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
		return PocketVirtualizerRuntime{}, fmt.Errorf("virtualizer Package %s is unavailable on this Computer", packageID)
	}
	trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "virtualizer-runtime:" + id, Capability: "computer.guest.lifecycle", PackageID: packageID, NodeID: inventory.NodeID,
	}, []packagekernel.ResolutionCandidate{{
		PackageID: packageID, PackageRoles: []packageprotocol.Role{packageprotocol.RoleOrganizer},
		NodeID:       inventory.NodeID,
		Capabilities: observedPackage.Capabilities, Status: observedPackage.Status, Trust: observedPackage.Ownership,
	}})
	if err != nil {
		return PocketVirtualizerRuntime{}, fmt.Errorf("resolve virtualizer Package %s: %w", packageID, err)
	}
	if trail.Status != packagekernel.ResolutionResolved {
		return PocketVirtualizerRuntime{}, fmt.Errorf("virtualizer Package %s cannot satisfy guest execution", packageID)
	}
	return PocketVirtualizerRuntime{
		Status:             "ready",
		Message:            "virtualizer execution foundation is available",
		ComputerNodeID:     inventory.NodeID,
		OrganizerPackageID: packageID,
		Hypervisor:         id,
		ObservedAt:         observedAt,
		Resolution:         trail,
	}, nil
}

// ObserveLocalGuestComputer records the parent Computer's observation of a
// virtualizer-created guest. It cannot turn a guest into a trusted node or
// expose a network address; that requires a separate explicit guest binding.
func (c *ControlPlane) ObserveLocalGuestComputer(loadID, organizerID string, hypervisor VMHypervisor, status LoadStatus) (ComputerGuest, error) {
	loadID, organizerID = strings.TrimSpace(loadID), strings.TrimSpace(organizerID)
	if loadID == "" || organizerID == "" {
		return ComputerGuest{}, errors.New("virtualizer load and Organizer Package are required")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return ComputerGuest{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return ComputerGuest{}, err
	}
	packageFound := false
	for _, pkg := range inventory.Computer.Packages {
		if pkg.ID == organizerID && pkg.SourceKind == "virtualization" && packageHasRole(pkg, PackageRoleOrganizer) {
			packageFound = true
			break
		}
	}
	if !packageFound {
		return ComputerGuest{}, fmt.Errorf("virtualizer Organizer Package %s is not observed on this Computer", organizerID)
	}
	now := time.Now().UTC()
	guest := ComputerGuest{
		ID:                   guestComputerID(loadID),
		VirtualizerLoadID:    loadID,
		VirtualizerPackageID: organizerID,
		Hypervisor:           strings.ToLower(strings.TrimSpace(string(hypervisor))),
		Status:               string(status),
		ObservedAt:           now,
	}
	guests := cloneComputerGuests(inventory.Computer.GuestComputers)
	for index, existing := range guests {
		if existing.ID == guest.ID {
			guest.HostNodeID = existing.HostNodeID
			guests[index] = guest
			inventory.Computer.GuestComputers = guests
			// Guest lifecycle is an attachment observation, not a full parent
			// Computer probe. Keep inventory freshness independent.
			if err := c.applyHostRuntimeInventory(inventory); err != nil {
				return ComputerGuest{}, err
			}
			return guest, nil
		}
	}
	inventory.Computer.GuestComputers = append(guests, guest)
	inventory.Relations = append(inventory.Relations, HostRuntimeRelation{
		Schema: "xallet.runtime.relation.v1", From: organizerID, To: guest.ID,
		Kind: packageRelationCreates, Evidence: []string{"virtualizer.load"}, Confidence: "high", ObservedAt: now,
	}, HostRuntimeRelation{
		Schema: "xallet.runtime.relation.v1", From: organizerID, To: guest.ID,
		Kind: packageRelationUses, Evidence: []string{"virtualizer.load", "guest.execution"}, Confidence: "high", ObservedAt: now,
	})
	sort.Slice(inventory.Computer.GuestComputers, func(i, j int) bool {
		return inventory.Computer.GuestComputers[i].ID < inventory.Computer.GuestComputers[j].ID
	})
	sort.Slice(inventory.Relations, func(i, j int) bool {
		if inventory.Relations[i].From == inventory.Relations[j].From {
			return inventory.Relations[i].To < inventory.Relations[j].To
		}
		return inventory.Relations[i].From < inventory.Relations[j].From
	})
	// Guest lifecycle is an attachment observation, not a full parent
	// Computer probe. Keep inventory freshness independent.
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return ComputerGuest{}, err
	}
	c.audit(inventory.EntityID, "COMPUTER_GUEST_OBSERVED", identity.NodeID, map[string]any{"guestComputerId": guest.ID, "virtualizerLoadId": loadID, "organizerPackageId": organizerID, "status": status})
	return guest, nil
}

// BindLocalGuestComputer attaches an observed guest to the guest's own trusted
// Xallet host node. It never copies addresses or guest-private configuration
// into the parent Computer record.
func (c *ControlPlane) BindLocalGuestComputer(guestID, hostNodeID string) (ComputerGuest, error) {
	guestID, hostNodeID = strings.TrimSpace(guestID), strings.TrimSpace(hostNodeID)
	if guestID == "" || hostNodeID == "" {
		return ComputerGuest{}, errors.New("guest computer and host node are required")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return ComputerGuest{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return ComputerGuest{}, err
	}
	node, found := c.store.GetNode(hostNodeID)
	if !found || !isRuntimePeer(node) || node.TrustLevel != NodeTrustTrusted || node.EntityID != inventory.EntityID {
		return ComputerGuest{}, errors.New("guest host node must be a trusted host in this entity")
	}
	for index := range inventory.Computer.GuestComputers {
		guest := &inventory.Computer.GuestComputers[index]
		if guest.ID != guestID {
			continue
		}
		guest.HostNodeID = hostNodeID
		guest.ObservedAt = time.Now().UTC()
		// Binding is a guest attachment update, not a full parent Computer
		// probe. Keep inventory freshness independent.
		if err := c.applyHostRuntimeInventory(inventory); err != nil {
			return ComputerGuest{}, err
		}
		c.audit(inventory.EntityID, "COMPUTER_GUEST_BOUND", identity.NodeID, map[string]any{"guestComputerId": guestID, "hostNodeId": hostNodeID})
		return *guest, nil
	}
	return ComputerGuest{}, errors.New("guest Computer not found")
}

// ResolveGuestOCIContainerRuntime resolves OCI execution inside a guest
// Computer using the guest host's separately published Computer inventory.
func (c *ControlPlane) ResolveGuestOCIContainerRuntime(guestID string, engine EngineID) (PocketContainerRuntime, error) {
	guest, guestInventory, err := c.guestComputerInventory(guestID)
	if err != nil {
		return PocketContainerRuntime{}, err
	}
	resolved, err := resolveOCIContainerRuntime(guestInventory, engine)
	if err != nil {
		return PocketContainerRuntime{}, err
	}
	resolved.GuestComputerID = guest.ID
	return resolved, nil
}

// ValidateGuestLoadPlacement proves that a guest-targeted command is still
// owned by this parent Computer at dispatch time. It deliberately re-resolves
// the guest rather than trusting a previously planned target node.
func (c *ControlPlane) ValidateGuestLoadPlacement(placement LoadPlacement) error {
	if strings.TrimSpace(placement.GuestComputerID) == "" {
		return nil
	}
	guest, inventory, err := c.guestComputerInventory(placement.GuestComputerID)
	if err != nil {
		return err
	}
	if guest.HostNodeID != placement.TargetNodeID {
		return errors.New("guest Computer binding no longer matches load placement target")
	}
	resolved, err := resolveOCIContainerRuntime(inventory, placement.EngineID)
	if err != nil {
		return err
	}
	if resolved.ComputerNodeID != placement.TargetNodeID {
		return errors.New("guest Computer OCI runtime no longer matches load placement target")
	}
	return nil
}

func (c *ControlPlane) guestComputerInventory(guestID string) (ComputerGuest, HostRuntimeInventory, error) {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return ComputerGuest{}, HostRuntimeInventory{}, err
	}
	parent, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return ComputerGuest{}, HostRuntimeInventory{}, err
	}
	var guest ComputerGuest
	for _, candidate := range parent.Computer.GuestComputers {
		if candidate.ID == strings.TrimSpace(guestID) {
			guest = candidate
			break
		}
	}
	if guest.ID == "" {
		return ComputerGuest{}, HostRuntimeInventory{}, errors.New("guest Computer not found")
	}
	if guest.Status != string(StatusRunning) {
		return ComputerGuest{}, HostRuntimeInventory{}, errors.New("guest Computer is not running")
	}
	if guest.HostNodeID == "" {
		return ComputerGuest{}, HostRuntimeInventory{}, errors.New("guest Computer has no trusted Xallet host binding")
	}
	node, found := c.store.GetNode(guest.HostNodeID)
	if !found || !isRuntimePeer(node) || node.TrustLevel != NodeTrustTrusted || node.EntityID != parent.EntityID {
		return ComputerGuest{}, HostRuntimeInventory{}, errors.New("guest Computer binding no longer targets a trusted host")
	}
	guestInventory, err := c.GetHostRuntimeInventory(guest.HostNodeID)
	if err != nil {
		return ComputerGuest{}, HostRuntimeInventory{}, fmt.Errorf("load guest Computer inventory: %w", err)
	}
	if guestInventory.EntityID != parent.EntityID {
		return ComputerGuest{}, HostRuntimeInventory{}, errors.New("guest Computer inventory belongs to another entity")
	}
	if !runtimeInventoryObservedFresh(guestInventory.ObservedAt, c.now()) {
		return ComputerGuest{}, HostRuntimeInventory{}, errors.New("guest Computer runtime inventory is stale")
	}
	return guest, guestInventory, nil
}

// observeVirtualMachineGuest projects a running local virtualizer Load into
// the parent Computer graph. It is best-effort: VM lifecycle must not fail
// merely because the optional control-plane inventory is unavailable.
func (s *Supervisor) observeVirtualMachineGuest(load Manifest, driver *Driver, status LoadStatus) {
	if driver == nil || driver.Kind != DriverVirtualMachine {
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		return
	}
	resolved, err := control.ResolveLocalVirtualizerRuntime(driver.Hypervisor)
	if err != nil {
		return
	}
	guest, err := control.ObserveLocalGuestComputer(load.ID, resolved.OrganizerPackageID, driver.Hypervisor, status)
	if err != nil {
		return
	}
	pocketID, item, found := s.store.loadPocketContext(load.ID)
	if !found || item.Kind != PocketItemVirtualizer {
		return
	}
	resolved.Status = string(status)
	resolved.Message = "guest Computer observed"
	resolved.GuestComputerID = guest.ID
	resolved.GuestNodeID = guest.HostNodeID
	resolved.ObservedAt = guest.ObservedAt
	_, _ = s.store.SetPocketItemVirtualizerRuntime(pocketID, item.ID, resolved)
}
