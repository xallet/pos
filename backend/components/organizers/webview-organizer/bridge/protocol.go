// Package bridge defines the engine-neutral wire contract implemented by
// cooperative browser experiences and native display-engine plugins.
package bridge

import orchestrator "github.com/akive/xallet/backend/protocol/webview"

const ProtocolVersion = "jangolova.bridge/v1alpha1"

const (
	MethodHello        = "hello"
	MethodCapabilities = "capabilities"
	MethodDescribe     = "describe"
	MethodAct          = "act"
	MethodEvents       = "events"
)

type Hello struct {
	ProtocolVersion string         `json:"protocolVersion"`
	Implementation  Implementation `json:"implementation"`
	Features        []string       `json:"features,omitempty"`
}

type Implementation struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type EventQuery struct {
	After string   `json:"after,omitempty"`
	Types []string `json:"types,omitempty"`
	Limit int      `json:"limit,omitempty"`
}

type EventBatch struct {
	Events []orchestrator.Event `json:"events"`
	Cursor string               `json:"cursor"`
}
