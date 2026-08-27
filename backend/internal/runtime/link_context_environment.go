package runtime

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ObserveLocalLinkContext materializes a trusted Link availability event as
// an attachment on the receiving Computer. The Link Package supplies the
// opaque Package and context identities; the kernel only validates trust,
// capability declarations, freshness, and host membership.
func (c *ControlPlane) ObserveLocalLinkContext(event ControlEvent) error {
	if event.Kind != ControlEventLinkContextAvailable {
		return fmt.Errorf("unexpected Link context event kind %q", event.Kind)
	}
	sourceNodeID := firstNonEmpty(event.SourceNodeID, event.NodeID)
	source, ok := c.store.GetNode(sourceNodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted {
		return ErrNodeNotTrusted
	}
	if !isLinkPeer(source) || !containsStringValue(source.Capabilities, "link.context") {
		return errors.New("Link context source must be a paired Link node with link.context")
	}
	packageID := strings.TrimSpace(stringValue(event.Payload["packageId"]))
	contextID := strings.TrimSpace(stringValue(event.Payload["contextId"]))
	if packageID == "" || contextID == "" {
		return errors.New("Link context event requires packageId and contextId")
	}

	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return err
	}
	if !computerHasPackage(inventory.Computer, packageID) {
		return fmt.Errorf("Link Package %q is not observed on this Computer", packageID)
	}
	now := c.now()
	observedAt := event.OccurredAt
	if observedAt.IsZero() || observedAtTooFarFuture(observedAt, now) {
		observedAt = now
	}
	context := ComputerLinkContext{
		ID: contextID, ComputerNodeID: identity.NodeID, PackageID: packageID,
		LinkNodeID: source.NodeID, Status: "available",
		Capabilities: contextCapabilities(source.Capabilities, payloadCapabilities(event.Payload["capabilities"])),
		ObservedAt:   observedAt,
	}
	contexts := inventory.Computer.LinkContexts[:0]
	for _, existing := range inventory.Computer.LinkContexts {
		if existing.ID != context.ID {
			contexts = append(contexts, existing)
		}
	}
	contexts = append(contexts, context)
	inventory.Computer.LinkContexts = contexts
	// A Link heartbeat proves only this external attachment is alive. It must
	// not make the whole Computer inventory look fresh: it says nothing about
	// unrelated Package or resource observations.
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return err
	}
	entity, err := c.GetEntity()
	if err != nil {
		return err
	}
	c.audit(entity.ID, "LINK_CONTEXT_AVAILABLE", context.ID, map[string]any{
		"packageId": packageID, "linkNodeId": source.NodeID, "capabilities": context.Capabilities,
	})
	c.recordReplicationValue("HOST_RUNTIME_INVENTORY_UPDATED", identity.NodeID, entity.ID, inventory)
	return nil
}

// MarkLocalStaleLinkContexts materializes expiry of live Link attachments in
// Computer inventory. It does not alter the Computer inventory timestamp:
// attachment health is not Computer health.
func (c *ControlPlane) MarkLocalStaleLinkContexts() (HostRuntimeInventory, bool, error) {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return HostRuntimeInventory{}, false, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return HostRuntimeInventory{}, false, err
	}
	now := c.now()
	staleIDs := markStaleLinkContexts(&inventory, now)
	if len(staleIDs) == 0 {
		return inventory, false, nil
	}
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return HostRuntimeInventory{}, false, err
	}
	entity, entityErr := c.GetEntity()
	if entityErr == nil {
		for _, contextID := range staleIDs {
			c.audit(entity.ID, "LINK_CONTEXT_STALE", contextID, nil)
		}
		c.recordReplicationValue("HOST_RUNTIME_INVENTORY_UPDATED", identity.NodeID, entity.ID, inventory)
		c.control("LINK_CONTEXT_HEALTH_CHANGED", entity.ID, map[string]any{"nodeId": identity.NodeID, "staleContextCount": len(staleIDs)})
	}
	return cloneHostRuntimeInventory(inventory), true, nil
}

func markStaleLinkContexts(inventory *HostRuntimeInventory, now time.Time) []string {
	if inventory == nil {
		return nil
	}
	staleIDs := []string{}
	for index := range inventory.Computer.LinkContexts {
		context := &inventory.Computer.LinkContexts[index]
		if context.Status != "available" || linkContextObservedFresh(context.ObservedAt, now) {
			continue
		}
		context.Status = "stale"
		staleIDs = append(staleIDs, context.ID)
	}
	return staleIDs
}

func computerHasPackage(computer Computer, packageID string) bool {
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return false
	}
	for _, pkg := range computer.Packages {
		if pkg.ID == packageID {
			return true
		}
	}
	return false
}

// contextCapabilities prevents a Link event from granting capabilities that
// the trusted Link node did not declare when it was paired. The Package owns
// the meaning of each capability string; the kernel only carries the set.
func contextCapabilities(source, reported []string) []string {
	allowed := map[string]bool{}
	for _, capability := range source {
		allowed[capability] = true
	}
	resolved := []string{}
	for _, capability := range reported {
		if allowed[capability] {
			resolved = append(resolved, capability)
		}
	}
	return uniqueSortedStrings(resolved)
}

func containsStringValue(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
