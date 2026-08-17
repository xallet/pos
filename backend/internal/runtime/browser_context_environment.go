package runtime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ObserveLocalBrowserContext materializes a trusted browser-link availability
// event as an attachment on the receiving host environment. The link node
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
	if !nodeHasRole(source, NodeRoleLink) || !containsStringValue(source.Capabilities, "browser.context") {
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
	now := c.now()
	observedAt := event.OccurredAt
	if observedAt.IsZero() || observedAt.After(now.Add(time.Minute)) {
		observedAt = now
	}
	context := NodeEnvironmentBrowserContext{
		ID:           browserContextEnvironmentID(source.NodeID),
		Browser:      browser,
		LinkNodeID:   source.NodeID,
		Status:       "available",
		Capabilities: browserContextCapabilities(source.Capabilities, payloadCapabilities(event.Payload["capabilities"])),
		ObservedAt:   observedAt,
	}
	contexts := inventory.Environment.BrowserContexts[:0]
	for _, existing := range inventory.Environment.BrowserContexts {
		if existing.ID != context.ID {
			contexts = append(contexts, existing)
		}
	}
	contexts = append(contexts, context)
	inventory.Environment.BrowserContexts = contexts
	inventory.Environment.ObservedAt = now
	inventory.ObservedAt = now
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

func browserContextEnvironmentID(linkNodeID string) string {
	digest := sha256.Sum256([]byte("xallet:browser-context/v1:" + linkNodeID))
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
	return value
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
