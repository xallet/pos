// Package display keeps the runtime-facing aliases for the Webview Organizer
// interaction contract during the display subsystem migration. Provider
// implementations live under the standalone Webview Organizer Package.
package display

import webviewprotocol "github.com/akive/xallet/backend/protocol/webview"

type Effect = webviewprotocol.Effect

const (
	EffectRead     = webviewprotocol.EffectRead
	EffectWrite    = webviewprotocol.EffectWrite
	EffectExternal = webviewprotocol.EffectExternal
)

type Capability = webviewprotocol.Capability
type Artifact = webviewprotocol.Artifact
type ObserveRequest = webviewprotocol.ObserveRequest
type Observation = webviewprotocol.Observation
type Event = webviewprotocol.Event
type EventRequest = webviewprotocol.EventRequest
type EventBatch = webviewprotocol.EventBatch
type ActionRequest = webviewprotocol.ActionRequest
type ActionResult = webviewprotocol.ActionResult
type Controller = webviewprotocol.Controller
type EventController = webviewprotocol.EventController
type Endpoint = webviewprotocol.Endpoint
