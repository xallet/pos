package runtime

import (
	"crypto/ed25519"
	"errors"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	browserprotocol "github.com/akive/xallet/backend/protocol/browser"
	"github.com/google/uuid"
)

const browserInboxCommandTTL = time.Minute

type BrowserInboxCommand = browserprotocol.InboxCommand
type BrowserInboxPollInput = browserprotocol.InboxPollRequest
type BrowserInboxResultInput = browserprotocol.InboxResultRequest

func (c *ControlPlane) QueueBrowserInboxCommand(pocketID, itemID, capability string, payload any) (BrowserInboxCommand, error) {
	capability = strings.TrimSpace(capability)
	encoded, err := browserprotocol.ValidateCommand(capability, payload)
	if err != nil {
		return BrowserInboxCommand{}, err
	}
	binding, found, err := c.GetBrowserBinding(pocketID, itemID)
	if err != nil || !found {
		if err != nil {
			return BrowserInboxCommand{}, err
		}
		return BrowserInboxCommand{}, errors.New("approved browser binding is required")
	}
	if !c.BrowserBindingHealthy(binding) || !containsStringValue(binding.Capabilities, capability) {
		return BrowserInboxCommand{}, errors.New("browser binding is not healthy or lacks the requested capability")
	}
	loadID := ""
	pocket, ok := c.store.GetPocketRecord(pocketID)
	if !ok {
		return BrowserInboxCommand{}, ErrPocketNotFound
	}
	for _, item := range pocket.Items {
		if item.ID == itemID && len(item.LoadIDs) == 1 {
			loadID = item.LoadIDs[0]
			break
		}
	}
	if loadID == "" {
		return BrowserInboxCommand{}, errors.New("browser Item proxy Load is not materialized")
	}
	state, ok := c.store.Get(loadID)
	if !ok || state.Status != StatusRunning || state.DesiredStatus != StatusRunning {
		return BrowserInboxCommand{}, errors.New("browser proxy Load is not active")
	}
	now := c.now()
	command := BrowserInboxCommand{ID: uuid.NewString(), LoadID: loadID, ContextID: binding.ContextID, Capability: capability, Payload: encoded, ExpiresAt: now.Add(browserInboxCommandTTL)}
	if err := c.browserInboxRepository().PutBrowserInboxCommand(packagekernel.BrowserInboxCommandRecord{ID: command.ID, PocketID: pocketID, ItemID: itemID, LoadID: command.LoadID, ContextID: command.ContextID, LinkNodeID: binding.LinkNodeID, Capability: command.Capability, Payload: append([]byte(nil), command.Payload...), Status: "queued", ExpiresAt: command.ExpiresAt, CreatedAt: now, UpdatedAt: now}); err != nil {
		return BrowserInboxCommand{}, err
	}
	entity, _ := c.GetEntity()
	c.audit(entity.ID, "BROWSER_INBOX_COMMAND_QUEUED", command.ID, map[string]any{"pocketId": pocketID, "itemId": itemID, "loadId": loadID, "contextId": binding.ContextID, "linkNodeId": binding.LinkNodeID, "capability": capability})
	return command, nil
}

func (c *ControlPlane) PollBrowserInbox(input BrowserInboxPollInput) ([]BrowserInboxCommand, error) {
	if err := c.verifyBrowserInboxPoll(input); err != nil {
		return nil, err
	}
	now := c.now()
	if err := c.browserInboxRepository().ExpireBrowserInboxCommands(now); err != nil {
		return nil, err
	}
	commands, err := c.browserInboxRepository().ClaimBrowserInboxCommands(input.NodeID, input.ContextID, now)
	if err != nil {
		return nil, err
	}
	values := []BrowserInboxCommand{}
	for _, record := range commands {
		values = append(values, BrowserInboxCommand{ID: record.ID, LoadID: record.LoadID, ContextID: record.ContextID, Capability: record.Capability, Payload: append([]byte(nil), record.Payload...), ExpiresAt: record.ExpiresAt})
	}
	return values, nil
}

func (c *ControlPlane) CompleteBrowserInboxCommand(input BrowserInboxResultInput) error {
	if err := c.verifyBrowserInboxResult(input); err != nil {
		return err
	}
	record, err := c.browserInboxRepository().GetBrowserInboxCommand(input.CommandID)
	if err != nil {
		return err
	}
	pocketID, itemID, loadID, contextID, linkNodeID, capability, status := record.PocketID, record.ItemID, record.LoadID, record.ContextID, record.LinkNodeID, record.Capability, record.Status
	if input.NodeID != linkNodeID || input.ContextID != contextID {
		return errors.New("browser inbox result does not match the bound context")
	}
	binding, found, err := c.GetBrowserBinding(pocketID, itemID)
	if err != nil || !found || binding.ContextID != contextID || binding.LinkNodeID != linkNodeID || !c.BrowserBindingHealthy(binding) {
		return errors.New("browser binding is no longer active")
	}
	state, ok := c.store.Get(loadID)
	if !ok || state.Status != StatusRunning {
		return errors.New("browser proxy Load is not active")
	}
	if status == "completed" {
		return nil
	}
	if status == "expired" {
		return errors.New("browser inbox command expired")
	}
	now := c.now()
	outcome := "completed"
	if !input.Success {
		outcome = "failed"
	}
	record.Status, record.Result, record.CompletedAt, record.UpdatedAt = outcome, input.ResultJSON, &now, now
	if err := c.browserInboxRepository().UpdateBrowserInboxCommand(record); err != nil {
		return err
	}
	entity, _ := c.GetEntity()
	c.audit(entity.ID, "BROWSER_INBOX_COMMAND_COMPLETED", input.CommandID, map[string]any{"loadId": loadID, "contextId": contextID, "linkNodeId": linkNodeID, "capability": capability, "success": input.Success})
	return nil
}

func (c *ControlPlane) verifyBrowserInboxPoll(input BrowserInboxPollInput) error {
	if input.NodeID == "" || input.ContextID == "" || input.OccurredAt.IsZero() || absDuration(c.now().Sub(input.OccurredAt)) > 2*time.Minute {
		return errors.New("invalid browser inbox poll")
	}
	node, ok := c.store.GetNode(input.NodeID)
	if !ok || node.TrustLevel == NodeTrustUntrusted || !isLinkPeer(node) {
		return ErrNodeNotTrusted
	}
	return verifyBrowserInboxSignature(node, input.Signature, browserInboxPollSigningPayload(input))
}

func (c *ControlPlane) verifyBrowserInboxResult(input BrowserInboxResultInput) error {
	if input.NodeID == "" || input.ContextID == "" || input.CommandID == "" || input.OccurredAt.IsZero() || absDuration(c.now().Sub(input.OccurredAt)) > 2*time.Minute {
		return errors.New("invalid browser inbox result")
	}
	node, ok := c.store.GetNode(input.NodeID)
	if !ok || node.TrustLevel == NodeTrustUntrusted || !isLinkPeer(node) {
		return ErrNodeNotTrusted
	}
	return verifyBrowserInboxSignature(node, input.Signature, browserInboxResultSigningPayload(input))
}

func verifyBrowserInboxSignature(node NodeRecord, signature, payload string) error {
	publicKey, err := browserprotocol.DecodeBase64(node.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("browser inbox source has no valid public key")
	}
	signed, err := browserprotocol.DecodeBase64(signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(payload), signed) {
		return errors.New("invalid browser inbox signature")
	}
	return nil
}

func browserInboxPollSigningPayload(input BrowserInboxPollInput) string {
	return browserprotocol.PollSigningPayload(input)
}
func browserInboxResultSigningPayload(input BrowserInboxResultInput) string {
	return browserprotocol.ResultSigningPayload(input)
}
func decodeBrowserInboxBase64(value string) ([]byte, error) {
	return browserprotocol.DecodeBase64(value)
}
func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

func browserUseCommandCapability(command string) string {
	return browserprotocol.CapabilityForCommand(command)
}
