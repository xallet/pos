// Package browser defines the signed inbox contract between xalletd and a
// browser Link peer. The Link executes browser APIs; xalletd owns routing,
// authorization, expiry, and durable command state.
package browser

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.browser.link.v1"

type InboxCommand struct {
	ID         string          `json:"id"`
	LoadID     string          `json:"loadId"`
	ContextID  string          `json:"contextId"`
	Capability string          `json:"capability"`
	Payload    json.RawMessage `json:"payload"`
	ExpiresAt  time.Time       `json:"expiresAt"`
}

type InboxPollRequest struct {
	NodeID     string    `json:"nodeId"`
	ContextID  string    `json:"contextId"`
	OccurredAt time.Time `json:"occurredAt"`
	Signature  string    `json:"signature"`
}

type InboxResultRequest struct {
	NodeID     string    `json:"nodeId"`
	ContextID  string    `json:"contextId"`
	CommandID  string    `json:"commandId"`
	Success    bool      `json:"success"`
	ResultJSON string    `json:"resultJson"`
	OccurredAt time.Time `json:"occurredAt"`
	Signature  string    `json:"signature"`
}

// ValidateCommand validates and encodes an approved browser command payload.
// It intentionally accepts only the small command vocabulary understood by
// the browser Link peer; provider-specific browser results never enter this
// contract.
func ValidateCommand(capability string, payload any) (json.RawMessage, error) {
	capability = strings.TrimSpace(capability)
	if !strings.HasPrefix(capability, "browser.") {
		return nil, errors.New("browser command capability must begin with browser.")
	}
	payloadMap, ok := payload.(map[string]any)
	if !ok {
		return nil, errors.New("browser command payload must be an object")
	}
	commandName, _ := payloadMap["command"].(string)
	if CapabilityForCommand(commandName) != capability {
		return nil, errors.New("browser command does not match the requested capability")
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func CapabilityForCommand(command string) string {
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

func PollSigningPayload(input InboxPollRequest) string {
	return strings.Join([]string{"xallet-browser-inbox-poll-v1", input.NodeID, input.ContextID, timeText(input.OccurredAt)}, "\n")
}

func ResultSigningPayload(input InboxResultRequest) string {
	digest := sha256.Sum256([]byte(input.ResultJSON))
	return strings.Join([]string{
		"xallet-browser-inbox-result-v1", input.NodeID, input.ContextID, input.CommandID,
		fmt.Sprintf("%t", input.Success), hex.EncodeToString(digest[:]), timeText(input.OccurredAt),
	}, "\n")
}

func DecodeBase64(value string) ([]byte, error) {
	if decoded, err := base64.RawStdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return base64.RawURLEncoding.DecodeString(value)
}

func timeText(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}
