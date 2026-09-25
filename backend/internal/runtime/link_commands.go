package runtime

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	linkprotocol "github.com/akive/xallet/backend/protocol/link"
	"github.com/google/uuid"
)

const (
	linkCommandTTL        = time.Minute
	linkCommandBasePath   = "/rpc/xallet.link.v1/commands"
	linkCommandPathPrefix = linkCommandBasePath + "/"
)

type LinkCommand = linkprotocol.Command
type LinkCommandPollInput = linkprotocol.PollRequest
type LinkCommandResultInput = linkprotocol.ResultRequest

// QueueLinkCommand admits an opaque command for a selected Link Package. The
// kernel checks the binding, capability grant, Load state, and payload shape;
// the Link Package owns the meaning of the payload and command vocabulary.
func (c *ControlPlane) QueueLinkCommand(pocketID, itemID, capability string, payload any) (LinkCommand, error) {
	capability = strings.TrimSpace(capability)
	if capability == "" {
		return LinkCommand{}, errors.New("Link command capability is required")
	}
	encoded, err := encodeLinkPayload(payload)
	if err != nil {
		return LinkCommand{}, err
	}
	binding, found, err := c.GetLinkBinding(pocketID, itemID)
	if err != nil || !found {
		if err != nil {
			return LinkCommand{}, err
		}
		return LinkCommand{}, errors.New("approved Link binding is required")
	}
	if !c.LinkBindingHealthy(binding) || !containsStringValue(binding.Capabilities, capability) {
		return LinkCommand{}, errors.New("Link binding is not healthy or lacks the requested capability")
	}
	loadID := ""
	pocket, ok := c.store.GetPocketRecord(pocketID)
	if !ok {
		return LinkCommand{}, ErrPocketNotFound
	}
	for _, item := range pocket.Items {
		if item.ID == itemID && len(item.LoadIDs) == 1 {
			loadID = item.LoadIDs[0]
			break
		}
	}
	if loadID == "" {
		return LinkCommand{}, errors.New("Link Item proxy Load is not materialized")
	}
	state, ok := c.store.Get(loadID)
	if !ok || state.Status != StatusRunning || state.DesiredStatus != StatusRunning {
		return LinkCommand{}, errors.New("Link proxy Load is not active")
	}
	now := c.now()
	command := LinkCommand{ID: uuid.NewString(), LoadID: loadID, ContextID: binding.ContextID, Capability: capability, Payload: encoded, ExpiresAt: now.Add(linkCommandTTL)}
	if err := c.linkCommandRepository().PutLinkCommand(packagekernel.LinkCommandRecord{ID: command.ID, PocketID: pocketID, ItemID: itemID, LoadID: command.LoadID, ContextID: command.ContextID, LinkNodeID: binding.LinkNodeID, Capability: command.Capability, Payload: append(json.RawMessage(nil), command.Payload...), Status: "queued", ExpiresAt: command.ExpiresAt, CreatedAt: now, UpdatedAt: now}); err != nil {
		return LinkCommand{}, err
	}
	entity, _ := c.GetEntity()
	c.audit(entity.ID, "LINK_COMMAND_QUEUED", command.ID, map[string]any{"pocketId": pocketID, "itemId": itemID, "loadId": loadID, "contextId": binding.ContextID, "linkNodeId": binding.LinkNodeID, "capability": capability})
	return command, nil
}

func encodeLinkPayload(payload any) (json.RawMessage, error) {
	if payload == nil {
		return json.RawMessage(`{}`), nil
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil || object == nil {
		return nil, errors.New("Link command payload must be an object")
	}
	return encoded, nil
}

func (c *ControlPlane) PollLinkCommands(input LinkCommandPollInput) ([]LinkCommand, error) {
	if err := c.verifyLinkCommandPoll(input); err != nil {
		return nil, err
	}
	now := c.now()
	if err := c.linkCommandRepository().ExpireLinkCommands(now); err != nil {
		return nil, err
	}
	commands, err := c.linkCommandRepository().ClaimLinkCommands(input.NodeID, input.ContextID, now)
	if err != nil {
		return nil, err
	}
	values := []LinkCommand{}
	for _, record := range commands {
		values = append(values, LinkCommand{ID: record.ID, LoadID: record.LoadID, ContextID: record.ContextID, Capability: record.Capability, Payload: append(json.RawMessage(nil), record.Payload...), ExpiresAt: record.ExpiresAt})
	}
	return values, nil
}

func (c *ControlPlane) CompleteLinkCommand(input LinkCommandResultInput) error {
	if err := c.verifyLinkCommandResult(input); err != nil {
		return err
	}
	record, err := c.linkCommandRepository().GetLinkCommand(input.CommandID)
	if err != nil {
		return err
	}
	pocketID, itemID, loadID, contextID, linkNodeID, capability, status := record.PocketID, record.ItemID, record.LoadID, record.ContextID, record.LinkNodeID, record.Capability, record.Status
	if input.NodeID != linkNodeID || input.ContextID != contextID {
		return errors.New("Link command result does not match the bound context")
	}
	binding, found, err := c.GetLinkBinding(pocketID, itemID)
	if err != nil || !found || binding.ContextID != contextID || binding.LinkNodeID != linkNodeID || !c.LinkBindingHealthy(binding) {
		return errors.New("Link binding is no longer active")
	}
	state, ok := c.store.Get(loadID)
	if !ok || state.Status != StatusRunning {
		return errors.New("Link proxy Load is not active")
	}
	if status == "completed" {
		return nil
	}
	if status == "expired" {
		return errors.New("Link command expired")
	}
	now := c.now()
	outcome := "completed"
	if !input.Success {
		outcome = "failed"
	}
	record.Status, record.Result, record.CompletedAt, record.UpdatedAt = outcome, input.ResultJSON, &now, now
	if err := c.linkCommandRepository().UpdateLinkCommand(record); err != nil {
		return err
	}
	entity, _ := c.GetEntity()
	c.audit(entity.ID, "LINK_COMMAND_COMPLETED", input.CommandID, map[string]any{"loadId": loadID, "contextId": contextID, "linkNodeId": linkNodeID, "capability": capability, "success": input.Success})
	return nil
}

func (c *ControlPlane) verifyLinkCommandPoll(input LinkCommandPollInput) error {
	if input.NodeID == "" || input.ContextID == "" || input.OccurredAt.IsZero() || absDuration(c.now().Sub(input.OccurredAt)) > 2*time.Minute {
		return errors.New("invalid Link command poll")
	}
	node, ok := c.store.GetNode(input.NodeID)
	if !ok || node.TrustLevel == NodeTrustUntrusted || !isLinkPeer(node) {
		return ErrNodeNotTrusted
	}
	return verifyLinkCommandSignature(node, input.Signature, linkCommandPollSigningPayload(input))
}

func (c *ControlPlane) verifyLinkCommandResult(input LinkCommandResultInput) error {
	if input.NodeID == "" || input.ContextID == "" || input.CommandID == "" || input.OccurredAt.IsZero() || absDuration(c.now().Sub(input.OccurredAt)) > 2*time.Minute {
		return errors.New("invalid Link command result")
	}
	node, ok := c.store.GetNode(input.NodeID)
	if !ok || node.TrustLevel == NodeTrustUntrusted || !isLinkPeer(node) {
		return ErrNodeNotTrusted
	}
	return verifyLinkCommandSignature(node, input.Signature, linkCommandResultSigningPayload(input))
}

func verifyLinkCommandSignature(node NodeRecord, signature, payload string) error {
	publicKey, err := linkprotocol.DecodeBase64(node.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("Link command source has no valid public key")
	}
	signed, err := linkprotocol.DecodeBase64(signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(payload), signed) {
		return errors.New("invalid Link command signature")
	}
	return nil
}

func linkCommandPollSigningPayload(input LinkCommandPollInput) string {
	return linkprotocol.PollSigningPayload(input)
}

func linkCommandResultSigningPayload(input LinkCommandResultInput) string {
	return linkprotocol.ResultSigningPayload(input)
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}
