package display

import (
	"encoding/json"
	"fmt"
	"time"
)

type WebRTCMessageType string

const (
	WebRTCOffer     WebRTCMessageType = "offer"
	WebRTCAnswer    WebRTCMessageType = "answer"
	WebRTCICE       WebRTCMessageType = "ice-candidate"
	WebRTCBye       WebRTCMessageType = "bye"
	WebRTCHeartbeat WebRTCMessageType = "heartbeat"
)

type WebRTCSignalingMessage struct {
	Type      WebRTCMessageType `json:"type"`
	SessionID string            `json:"sessionId"`
	From      string            `json:"from"`
	To        string            `json:"to,omitempty"`
	Payload   json.RawMessage   `json:"payload,omitempty"`
	SentAt    time.Time         `json:"sentAt"`
}

func (m WebRTCSignalingMessage) Validate() error {
	if m.SessionID == "" || m.From == "" {
		return fmt.Errorf("WebRTC signaling message requires sessionId and from")
	}
	switch m.Type {
	case WebRTCOffer, WebRTCAnswer, WebRTCICE, WebRTCBye, WebRTCHeartbeat:
	default:
		return fmt.Errorf("unsupported WebRTC signaling message type %q", m.Type)
	}
	if len(m.Payload) > 512*1024 {
		return fmt.Errorf("WebRTC signaling payload exceeds 512 KiB")
	}
	return nil
}
