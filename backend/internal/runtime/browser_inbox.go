package runtime

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const browserInboxCommandTTL = time.Minute

type BrowserInboxCommand struct {
	ID         string          `json:"id"`
	LoadID     string          `json:"loadId"`
	ContextID  string          `json:"contextId"`
	Capability string          `json:"capability"`
	Payload    json.RawMessage `json:"payload"`
	ExpiresAt  time.Time       `json:"expiresAt"`
}

type BrowserInboxPollInput struct {
	NodeID     string    `json:"nodeId"`
	ContextID  string    `json:"contextId"`
	OccurredAt time.Time `json:"occurredAt"`
	Signature  string    `json:"signature"`
}

type BrowserInboxResultInput struct {
	NodeID     string    `json:"nodeId"`
	ContextID  string    `json:"contextId"`
	CommandID  string    `json:"commandId"`
	Success    bool      `json:"success"`
	ResultJSON string    `json:"resultJson"`
	OccurredAt time.Time `json:"occurredAt"`
	Signature  string    `json:"signature"`
}

func (c *ControlPlane) QueueBrowserInboxCommand(pocketID, itemID, capability string, payload any) (BrowserInboxCommand, error) {
	capability = strings.TrimSpace(capability)
	if !strings.HasPrefix(capability, "browser.") {
		return BrowserInboxCommand{}, errors.New("browser command capability must begin with browser.")
	}
	payloadMap, ok := payload.(map[string]any)
	if !ok {
		return BrowserInboxCommand{}, errors.New("browser command payload must be an object")
	}
	commandName, _ := payloadMap["command"].(string)
	if browserUseCommandCapability(commandName) != capability {
		return BrowserInboxCommand{}, errors.New("browser command does not match the requested capability")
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
	encoded, err := json.Marshal(payload)
	if err != nil {
		return BrowserInboxCommand{}, err
	}
	now := c.now()
	command := BrowserInboxCommand{ID: uuid.NewString(), LoadID: loadID, ContextID: binding.ContextID, Capability: capability, Payload: encoded, ExpiresAt: now.Add(browserInboxCommandTTL)}
	_, err = c.db.Exec(`INSERT INTO browser_inbox_commands(id,pocket_id,item_id,load_id,context_id,link_node_id,capability,payload,status,expires_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, command.ID, pocketID, itemID, command.LoadID, command.ContextID, binding.LinkNodeID, command.Capability, string(command.Payload), "queued", timeText(command.ExpiresAt), timeText(now), timeText(now))
	if err != nil {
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
	_, _ = c.db.Exec(`UPDATE browser_inbox_commands SET status='expired',updated_at=? WHERE status IN ('queued','delivered') AND expires_at<?`, timeText(now), timeText(now))
	rows, err := c.db.Query(`SELECT id,load_id,capability,payload,expires_at FROM browser_inbox_commands WHERE link_node_id=? AND context_id=? AND status='queued' AND expires_at>=? ORDER BY created_at`, input.NodeID, input.ContextID, timeText(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []BrowserInboxCommand{}
	for rows.Next() {
		var command BrowserInboxCommand
		var payload, expires string
		if err := rows.Scan(&command.ID, &command.LoadID, &command.Capability, &payload, &expires); err != nil {
			return nil, err
		}
		command.ContextID = input.ContextID
		command.Payload = json.RawMessage(payload)
		command.ExpiresAt = parseTime(expires)
		values = append(values, command)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, command := range values {
		_, _ = c.db.Exec(`UPDATE browser_inbox_commands SET status='delivered',updated_at=? WHERE id=? AND status='queued'`, timeText(now), command.ID)
	}
	return values, nil
}

func (c *ControlPlane) CompleteBrowserInboxCommand(input BrowserInboxResultInput) error {
	if err := c.verifyBrowserInboxResult(input); err != nil {
		return err
	}
	var pocketID, itemID, loadID, contextID, linkNodeID, capability, status string
	err := c.db.QueryRow(`SELECT pocket_id,item_id,load_id,context_id,link_node_id,capability,status FROM browser_inbox_commands WHERE id=?`, input.CommandID).Scan(&pocketID, &itemID, &loadID, &contextID, &linkNodeID, &capability, &status)
	if err != nil {
		return err
	}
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
	_, err = c.db.Exec(`UPDATE browser_inbox_commands SET status=?,result=?,completed_at=?,updated_at=? WHERE id=?`, outcome, input.ResultJSON, timeText(now), timeText(now), input.CommandID)
	if err != nil {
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
	if !ok || node.TrustLevel == NodeTrustUntrusted || !nodeHasRole(node, NodeRoleLink) {
		return ErrNodeNotTrusted
	}
	return verifyBrowserInboxSignature(node, input.Signature, browserInboxPollSigningPayload(input))
}

func (c *ControlPlane) verifyBrowserInboxResult(input BrowserInboxResultInput) error {
	if input.NodeID == "" || input.ContextID == "" || input.CommandID == "" || input.OccurredAt.IsZero() || absDuration(c.now().Sub(input.OccurredAt)) > 2*time.Minute {
		return errors.New("invalid browser inbox result")
	}
	node, ok := c.store.GetNode(input.NodeID)
	if !ok || node.TrustLevel == NodeTrustUntrusted || !nodeHasRole(node, NodeRoleLink) {
		return ErrNodeNotTrusted
	}
	return verifyBrowserInboxSignature(node, input.Signature, browserInboxResultSigningPayload(input))
}

func verifyBrowserInboxSignature(node NodeRecord, signature, payload string) error {
	publicKey, err := decodeBrowserInboxBase64(node.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("browser inbox source has no valid public key")
	}
	signed, err := decodeBrowserInboxBase64(signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(payload), signed) {
		return errors.New("invalid browser inbox signature")
	}
	return nil
}

func browserInboxPollSigningPayload(input BrowserInboxPollInput) string {
	return strings.Join([]string{"xallet-browser-inbox-poll-v1", input.NodeID, input.ContextID, timeText(input.OccurredAt)}, "\n")
}
func browserInboxResultSigningPayload(input BrowserInboxResultInput) string {
	digest := sha256.Sum256([]byte(input.ResultJSON))
	return strings.Join([]string{"xallet-browser-inbox-result-v1", input.NodeID, input.ContextID, input.CommandID, fmt.Sprintf("%t", input.Success), hex.EncodeToString(digest[:]), timeText(input.OccurredAt)}, "\n")
}
func decodeBrowserInboxBase64(value string) ([]byte, error) {
	if decoded, err := base64.RawStdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return base64.RawURLEncoding.DecodeString(value)
}
func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

func browserUseCommandCapability(command string) string {
	switch strings.TrimSpace(command) {
	case "open_url", "get_active_tab":
		return "browser.tabs"
	case "observe_page", "click", "type", "extract_text":
		return "browser.dom"
	case "run_script":
		return "browser.scripting"
	case "screenshot":
		return "browser.screenshot"
	default:
		return ""
	}
}
