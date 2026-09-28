// Package link defines the provider-neutral command envelope used by a Link
// peer that exposes a Package capability. The kernel routes opaque payloads;
// the selected Link Package owns their interpretation and validation.
package link

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.link.v1"

// Command is an opaque capability invocation queued for a Link context. The
// core deliberately does not know which application or user-facing
// integration owns the Package context.
type Command struct {
	ID         string          `json:"id"`
	LoadID     string          `json:"loadId"`
	ContextID  string          `json:"contextId"`
	Capability string          `json:"capability"`
	Payload    json.RawMessage `json:"payload"`
	ExpiresAt  time.Time       `json:"expiresAt"`
}

type PollRequest struct {
	NodeID     string    `json:"nodeId"`
	ContextID  string    `json:"contextId"`
	OccurredAt time.Time `json:"occurredAt"`
	Signature  string    `json:"signature"`
}

type ResultRequest struct {
	NodeID     string    `json:"nodeId"`
	ContextID  string    `json:"contextId"`
	CommandID  string    `json:"commandId"`
	Success    bool      `json:"success"`
	ResultJSON string    `json:"resultJson"`
	OccurredAt time.Time `json:"occurredAt"`
	Signature  string    `json:"signature"`
}

func PollSigningPayload(input PollRequest) string {
	return strings.Join([]string{Version + ":poll", input.NodeID, input.ContextID, timeText(input.OccurredAt)}, "\n")
}

func ResultSigningPayload(input ResultRequest) string {
	digest := sha256.Sum256([]byte(input.ResultJSON))
	return strings.Join([]string{
		Version + ":result", input.NodeID, input.ContextID, input.CommandID,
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
