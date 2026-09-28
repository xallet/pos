package display

import (
	"encoding/json"
	"testing"
)

func TestWebRTCSignalingMessageValidation(t *testing.T) {
	message := WebRTCSignalingMessage{Type: WebRTCOffer, SessionID: "viewer-one", From: "viewer", Payload: json.RawMessage(`{"sdp":"offer"}`)}
	if err := message.Validate(); err != nil {
		t.Fatal(err)
	}
	message.Type = "invalid"
	if err := message.Validate(); err == nil {
		t.Fatal("invalid WebRTC signaling message accepted")
	}
}
