// Package display defines Xallet-owned contracts for observing and operating
// display runtimes. These are protocol and interface types, not an AI agent
// runtime.
package display

import (
	"context"
	"encoding/json"
	"time"
)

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
	After string
	Types []string
	Limit int
	Wait  time.Duration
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
