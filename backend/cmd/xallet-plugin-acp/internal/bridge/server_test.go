package acp

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/akive/xallet/backend/cmd/xallet-plugin-acp/internal/sink"
)

func TestNewSessionEmitsXalletActivityPayload(t *testing.T) {
	var received sink.ActivityPayload

	httpServer := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Fatalf("unexpected method: %s", request.Method)
		}
		if request.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("unexpected authorization header: %s", request.Header.Get("Authorization"))
		}

		if err := json.NewDecoder(request.Body).Decode(&received); err != nil {
			t.Fatalf("decode request body: %v", err)
		}

		response.Header().Set("Content-Type", "application/json")
		_, _ = response.Write([]byte(`{"state":"accepted","stopReason":"end_turn"}`))
	}))
	defer httpServer.Close()

	server := NewServer(log.New(io.Discard, "", 0), sink.NewClient(sink.Config{
		EventSinkURL:       httpServer.URL,
		EventSinkToken:     "test-token",
		SourceNodeID:       "node-1",
		DefaultWorkspaceID: "workspace-1",
		SessionPurpose:     "execution",
		SessionTitle:       "ACP Session",
	}))

	response := server.newSession(context.Background(), "request-1", map[string]any{
		"title":    "Code Session",
		"clientId": "codex",
	})
	if response.Error != nil {
		t.Fatalf("newSession returned error: %+v", response.Error)
	}

	if received.Schema != "xallet.acp.activity.v1" {
		t.Fatalf("unexpected schema: %s", received.Schema)
	}
	if received.Type != "session.created" {
		t.Fatalf("unexpected event type: %s", received.Type)
	}
	if received.Source.System != "xallet" {
		t.Fatalf("unexpected source system: %s", received.Source.System)
	}
	if received.Source.NodeID != "node-1" {
		t.Fatalf("unexpected source node id: %s", received.Source.NodeID)
	}
	if received.Source.ClientID != "codex" {
		t.Fatalf("unexpected client id: %s", received.Source.ClientID)
	}
	if received.Session.Title != "Code Session" {
		t.Fatalf("unexpected session title: %s", received.Session.Title)
	}
	if received.Session.WorkspaceID != "workspace-1" {
		t.Fatalf("unexpected workspace id: %s", received.Session.WorkspaceID)
	}
}

func TestPromptSessionWorksWithoutConfiguredSink(t *testing.T) {
	server := NewServer(log.New(io.Discard, "", 0), sink.NewClient(sink.Config{
		DefaultWorkspaceID: "workspace-1",
		SessionPurpose:     "execution",
		SessionTitle:       "ACP Session",
	}))

	newSessionResponse := server.newSession(context.Background(), "request-1", map[string]any{})
	if newSessionResponse.Error != nil {
		t.Fatalf("newSession returned error: %+v", newSessionResponse.Error)
	}

	newSessionResult, ok := newSessionResponse.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected new session result: %#v", newSessionResponse.Result)
	}
	sessionID, ok := newSessionResult["sessionId"].(string)
	if !ok || sessionID == "" {
		t.Fatalf("missing session id in result: %#v", newSessionResult)
	}

	promptResponse := server.promptSession(context.Background(), "request-2", map[string]any{
		"sessionId": sessionID,
		"prompt":    "What changed?",
	}, io.Discard)
	if promptResponse.Error != nil {
		t.Fatalf("promptSession returned error: %+v", promptResponse.Error)
	}

	promptResult, ok := promptResponse.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected prompt result: %#v", promptResponse.Result)
	}
	message, ok := promptResult["message"].(map[string]any)
	if !ok {
		t.Fatalf("missing message in result: %#v", promptResult)
	}
	content, ok := message["content"].([]map[string]any)
	if !ok || len(content) != 1 {
		t.Fatalf("unexpected message content: %#v", message["content"])
	}
	if content[0]["text"] != "Xallet delivered the activity payload." {
		t.Fatalf("unexpected fallback response text: %#v", content[0]["text"])
	}
}
