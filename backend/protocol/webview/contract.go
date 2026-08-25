// Package webview defines Xallet-owned contracts for observing and operating
// browser-backed webviews. These are protocol and interface types, not an AI
// agent runtime.
package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.webview.v1"

type Operation string

const (
	OperationAttach  Operation = "attach"
	OperationObserve Operation = "observe"
	OperationAct     Operation = "act"
	OperationEvents  Operation = "events"
	OperationClose   Operation = "close"
)

// Request is the typed intent carried inside xallet.plugin.v1. Endpoint URLs,
// selectors, page state, and artifacts stay within the authorized Webview
// Organizer boundary and are never treated as public Computer graph state.
type Request struct {
	Protocol  string          `json:"protocol"`
	RequestID string          `json:"requestId"`
	Operation Operation       `json:"operation"`
	SessionID string          `json:"sessionId"`
	Adapter   string          `json:"adapter,omitempty"`
	Address   string          `json:"address,omitempty"`
	TargetURL string          `json:"targetUrl,omitempty"`
	Options   json.RawMessage `json:"options,omitempty"`
	Action    *ActionRequest  `json:"action,omitempty"`
	Events    *EventRequest   `json:"events,omitempty"`
}

type Response struct {
	Protocol     string        `json:"protocol"`
	RequestID    string        `json:"requestId"`
	OK           bool          `json:"ok"`
	Error        string        `json:"error,omitempty"`
	SessionID    string        `json:"sessionId,omitempty"`
	Status       string        `json:"status,omitempty"`
	Capabilities []Capability  `json:"capabilities,omitempty"`
	Observation  *Observation  `json:"observation,omitempty"`
	Action       *ActionResult `json:"action,omitempty"`
	Events       *EventBatch   `json:"events,omitempty"`
}

type Effect string

const (
	EffectRead     Effect = "read"
	EffectWrite    Effect = "write"
	EffectExternal Effect = "external"
)

type Capability struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
	Effect      Effect          `json:"effect"`
}

type Artifact struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	URI       string `json:"uri"`
}

type ObserveRequest struct {
	Input json.RawMessage `json:"input,omitempty"`
}

type Observation struct {
	ObservedAt  time.Time       `json:"observedAt"`
	State       json.RawMessage `json:"state,omitempty"`
	Events      []Event         `json:"events,omitempty"`
	EventCursor string          `json:"eventCursor,omitempty"`
	Artifacts   []Artifact      `json:"artifacts,omitempty"`
}

type Event struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurredAt"`
	Data       json.RawMessage `json:"data,omitempty"`
}

type EventRequest struct {
	After string        `json:"after,omitempty"`
	Types []string      `json:"types,omitempty"`
	Limit int           `json:"limit,omitempty"`
	Wait  time.Duration `json:"wait,omitempty"`
}

type EventBatch struct {
	Events []Event `json:"events"`
	Cursor string  `json:"cursor"`
}

type ActionRequest struct {
	Name           string          `json:"name"`
	Input          json.RawMessage `json:"input,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
}

type ActionResult struct {
	Output      json.RawMessage `json:"output,omitempty"`
	Observation *Observation    `json:"observation,omitempty"`
	Artifacts   []Artifact      `json:"artifacts,omitempty"`
}

type Controller interface {
	Close(context.Context) error
	Capabilities(context.Context) ([]Capability, error)
	Observe(context.Context, ObserveRequest) (Observation, error)
	Act(context.Context, ActionRequest) (ActionResult, error)
}

type EventController interface {
	Events(context.Context, EventRequest) (EventBatch, error)
}

type Endpoint struct {
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	URL        string `json:"url,omitempty"`
	TargetPort int    `json:"targetPort,omitempty"`
	Visibility string `json:"visibility"`
}

func NewRequest(requestID string, operation Operation) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: operation}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported webview protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("webview request id is required")
	}
	if strings.TrimSpace(request.SessionID) == "" {
		return fmt.Errorf("webview session id is required")
	}
	switch request.Operation {
	case OperationAttach:
		if strings.TrimSpace(request.Adapter) == "" {
			return fmt.Errorf("webview adapter is required")
		}
	case OperationObserve, OperationEvents, OperationClose:
	case OperationAct:
		if request.Action == nil || strings.TrimSpace(request.Action.Name) == "" {
			return fmt.Errorf("webview action is required")
		}
	default:
		return fmt.Errorf("unsupported webview operation %q", request.Operation)
	}
	if request.Events != nil && request.Events.Limit < 0 {
		return fmt.Errorf("webview event limit cannot be negative")
	}
	return nil
}
