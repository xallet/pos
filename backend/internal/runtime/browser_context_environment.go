package runtime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ObserveLocalBrowserContext materializes a trusted browser-link availability
// event as an attachment on the receiving Computer. The link node
// remains the source of browser actions; the host only learns that a granted
// browser context is currently reporting availability.
func (c *ControlPlane) ObserveLocalBrowserContext(event ControlEvent) error {
	if event.Kind != ControlEventBrowserContextAvailable {
		return fmt.Errorf("unexpected browser context event kind %q", event.Kind)
	}
	sourceNodeID := firstNonEmpty(event.SourceNodeID, event.NodeID)
	source, ok := c.store.GetNode(sourceNodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted {
		return ErrNodeNotTrusted
	}
	if !isLinkPeer(source) || !containsStringValue(source.Capabilities, "browser.context") {
		return errors.New("browser context source must be a paired browser link node")
	}
	browser := normalizeBrowserContextBrowser(stringValue(event.Payload["browser"]))
	if browser == "" {
		return errors.New("browser context event requires a browser identifier")
	}

	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return err
	}
	managerID := browserManagerID(browser)
	if !computerHasBrowserManager(inventory.Computer, managerID) {
		return fmt.Errorf("browser manager %q is not observed on this Computer", managerID)
	}
	now := c.now()
	observedAt := event.OccurredAt
	if observedAt.IsZero() || observedAtTooFarFuture(observedAt, now) {
		observedAt = now
	}
	context := ComputerBrowserContext{
		ID:             browserContextID(source.NodeID, managerID),
		ComputerNodeID: identity.NodeID,
		Browser:        browser,
		ManagerID:      managerID,
		LinkNodeID:     source.NodeID,
		Status:         "available",
		Capabilities:   browserContextCapabilities(source.Capabilities, payloadCapabilities(event.Payload["capabilities"])),
		ObservedAt:     observedAt,
	}
	contexts := inventory.Computer.BrowserContexts[:0]
	for _, existing := range inventory.Computer.BrowserContexts {
		if existing.ID != context.ID {
			contexts = append(contexts, existing)
		}
	}
	contexts = append(contexts, context)
	inventory.Computer.BrowserContexts = contexts
	// A browser-link heartbeat proves only this external attachment is alive.
	// It must not make the whole Computer inventory look fresh: it says
	// nothing about OCI engines, display facilities, packages, or layers.
	// The per-context ObservedAt field is the attachment's freshness clock.
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return err
	}
	entity, err := c.GetEntity()
	if err != nil {
		return err
	}
	c.audit(entity.ID, "BROWSER_CONTEXT_AVAILABLE", context.ID, map[string]any{
		"browser": browser, "linkNodeId": source.NodeID, "capabilities": context.Capabilities,
	})
	c.recordReplicationValue("HOST_RUNTIME_INVENTORY_UPDATED", identity.NodeID, entity.ID, inventory)
	return nil
}

// MarkLocalStaleBrowserContexts materializes the expiry of live browser-link
// attachments in Computer inventory. BrowserBindingHealthy already treats an
// overdue heartbeat as unavailable, but recording `stale` gives operators and
// peer replicas the same explicit observed state. It does not alter the
// Computer inventory timestamp: attachment health is not Computer health.
func (c *ControlPlane) MarkLocalStaleBrowserContexts() (HostRuntimeInventory, bool, error) {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return HostRuntimeInventory{}, false, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return HostRuntimeInventory{}, false, err
	}
	now := c.now()
	staleIDs := markStaleBrowserContexts(&inventory, now)
	if len(staleIDs) == 0 {
		return inventory, false, nil
	}
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return HostRuntimeInventory{}, false, err
	}
	entity, entityErr := c.GetEntity()
	if entityErr == nil {
		for _, contextID := range staleIDs {
			c.audit(entity.ID, "BROWSER_CONTEXT_STALE", contextID, nil)
		}
		c.recordReplicationValue("HOST_RUNTIME_INVENTORY_UPDATED", identity.NodeID, entity.ID, inventory)
		c.control("BROWSER_CONTEXT_HEALTH_CHANGED", entity.ID, map[string]any{"nodeId": identity.NodeID, "staleContextCount": len(staleIDs)})
	}
	return cloneHostRuntimeInventory(inventory), true, nil
}

// markStaleBrowserContexts changes only the attachment state carried by an
// inventory value. Both a host and its elected entity coordinator use this
// shared transition; the caller owns persistence, audit, and replication.
func markStaleBrowserContexts(inventory *HostRuntimeInventory, now time.Time) []string {
	if inventory == nil {
		return nil
	}
	staleIDs := []string{}
	for index := range inventory.Computer.BrowserContexts {
		context := &inventory.Computer.BrowserContexts[index]
		if context.Status != "available" || browserContextObservedFresh(context.ObservedAt, now) {
			continue
		}
		context.Status = "stale"
		staleIDs = append(staleIDs, context.ID)
	}
	return staleIDs
}

func browserContextID(linkNodeID, managerID string) string {
	digest := sha256.Sum256([]byte("xallet:browser-context/v1:" + linkNodeID + ":" + managerID))
	return fmt.Sprintf("browser-context-%x", digest[:12])
}

func normalizeBrowserContextBrowser(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || len(value) > 64 {
		return ""
	}
	for _, character := range value {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
			return ""
		}
	}
	switch value {
	case "chrome":
		return "google-chrome"
	case "edge":
		return "microsoft-edge"
	}
	return value
}

func computerHasBrowserManager(computer Computer, managerID string) bool {
	for _, manager := range computer.Managers {
		if manager.ID == managerID && manager.ManagerType == "browser" {
			return true
		}
	}
	for _, pkg := range computer.Packages {
		if pkg.ID != managerID {
			continue
		}
		if pkg.ManagerType == "browser" || pkg.Kind == "browser" || packageHasRole(pkg, PackageRoleManager) {
			return true
		}
	}
	return false
}

func browserContextCapabilities(source, reported []string) []string {
	allowed := map[string]bool{}
	for _, capability := range source {
		if strings.HasPrefix(capability, "browser.") {
			allowed[capability] = true
		}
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
