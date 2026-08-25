// Package webvieworganizer is the standalone Organizer Package for browser
// webviews. It owns CDP and page-scene connections; xalletd owns authorization,
// session identity, and the normalized Package graph.
package webvieworganizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/akive/xallet/backend/components/organizers/webview-organizer/cdp"
	"github.com/akive/xallet/backend/components/organizers/webview-organizer/webscene"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

const (
	DefaultPluginID      = "xallet.io/webview-organizer"
	DefaultPluginVersion = "0.1.0"
)

type AttachFunc func(context.Context, webviewprotocol.Request) (webviewprotocol.Controller, error)

type Config struct {
	PluginID string
	Version  string
	Attach   AttachFunc
}

type Handler struct {
	config   Config
	mu       sync.Mutex
	sessions map[string]webviewprotocol.Controller
}

func NewHandler(config Config) *Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.Attach == nil {
		config.Attach = attachController
	}
	return &Handler{config: config, sessions: make(map[string]webviewprotocol.Controller)}
}

func (h *Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

func (h *Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Organizer Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("webview Organizer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "webview Organizer is ready"})
	case pluginprotocol.OperationApply:
		return h.apply(ctx, request)
	case pluginprotocol.OperationObserve:
		return h.observe(ctx, request)
	case pluginprotocol.OperationRemove:
		return h.close(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported webview Organizer operation %q", request.Operation))
	}
}

// AttachController is the public development adapter for the Webview
// Organizer. The runtime may use it only for an unconfigured local fallback;
// normal composed operation uses the same handler through Package IPC. CDP
// and page-scene mechanics remain private to this Package.
func AttachController(ctx context.Context, request webviewprotocol.Request) (webviewprotocol.Controller, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	if request.Operation != webviewprotocol.OperationAttach {
		return nil, errors.New("webview attach request is required")
	}
	return attachController(ctx, request)
}

func (h *Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityHealth},
		Provides:     []string{"webview.cdp", "webview.dom", "webview.screenshot", "webview.scene"},
		Permissions:  []string{"network:browser", "filesystem:artifacts"},
	}
}

func (h *Handler) apply(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request, webviewprotocol.OperationAct)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	switch input.Operation {
	case webviewprotocol.OperationAttach:
		controller, attachErr := h.config.Attach(ctx, input)
		if attachErr != nil {
			return pluginprotocol.ErrorResponse(request, errors.New("webview Organizer attach failed"))
		}
		h.mu.Lock()
		if _, exists := h.sessions[input.SessionID]; exists {
			h.mu.Unlock()
			_ = controller.Close(context.Background())
			return pluginprotocol.ErrorResponse(request, errors.New("webview session is already attached"))
		}
		h.sessions[input.SessionID] = controller
		h.mu.Unlock()
		return h.encode(request, webviewprotocol.Response{Protocol: webviewprotocol.Version, RequestID: input.RequestID, OK: true, SessionID: input.SessionID, Status: "ready"}, "webview session attached")
	case webviewprotocol.OperationAct:
		controller, found := h.session(input.SessionID)
		if !found {
			return pluginprotocol.ErrorResponse(request, errors.New("webview session is not attached"))
		}
		result, actErr := controller.Act(ctx, *input.Action)
		if actErr != nil {
			return pluginprotocol.ErrorResponse(request, errors.New("webview action failed"))
		}
		return h.encode(request, webviewprotocol.Response{Protocol: webviewprotocol.Version, RequestID: input.RequestID, OK: true, SessionID: input.SessionID, Status: "ready", Action: &result}, "webview action completed")
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("webview apply operation %q is unsupported", input.Operation))
	}
}

func (h *Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request, webviewprotocol.OperationObserve)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	controller, found := h.session(input.SessionID)
	if !found {
		return pluginprotocol.ErrorResponse(request, errors.New("webview session is not attached"))
	}
	switch input.Operation {
	case webviewprotocol.OperationObserve:
		capabilities, capabilityErr := controller.Capabilities(ctx)
		if capabilityErr != nil {
			return pluginprotocol.ErrorResponse(request, errors.New("webview capability observation failed"))
		}
		observation, observeErr := controller.Observe(ctx, webviewprotocol.ObserveRequest{})
		if observeErr != nil {
			return pluginprotocol.ErrorResponse(request, errors.New("webview observation failed"))
		}
		return h.encode(request, webviewprotocol.Response{Protocol: webviewprotocol.Version, RequestID: input.RequestID, OK: true, SessionID: input.SessionID, Status: "ready", Capabilities: capabilities, Observation: &observation}, "webview observation ready")
	case webviewprotocol.OperationEvents:
		eventController, ok := controller.(webviewprotocol.EventController)
		if !ok {
			return pluginprotocol.ErrorResponse(request, errors.New("webview session does not expose events"))
		}
		events := webviewprotocol.EventRequest{}
		if input.Events != nil {
			events = *input.Events
		}
		batch, eventErr := eventController.Events(ctx, events)
		if eventErr != nil {
			return pluginprotocol.ErrorResponse(request, errors.New("webview event observation failed"))
		}
		return h.encode(request, webviewprotocol.Response{Protocol: webviewprotocol.Version, RequestID: input.RequestID, OK: true, SessionID: input.SessionID, Status: "ready", Events: &batch}, "webview events ready")
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("webview observe operation %q is unsupported", input.Operation))
	}
}

func (h *Handler) close(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request, webviewprotocol.OperationClose)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	h.mu.Lock()
	controller := h.sessions[input.SessionID]
	h.mu.Unlock()
	if controller == nil {
		return h.encode(request, webviewprotocol.Response{Protocol: webviewprotocol.Version, RequestID: input.RequestID, OK: true, SessionID: input.SessionID, Status: "stopped"}, "webview session already stopped")
	}
	if closeErr := controller.Close(ctx); closeErr != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("webview session close failed"))
	}
	h.mu.Lock()
	if h.sessions[input.SessionID] == controller {
		delete(h.sessions, input.SessionID)
	}
	h.mu.Unlock()
	return h.encode(request, webviewprotocol.Response{Protocol: webviewprotocol.Version, RequestID: input.RequestID, OK: true, SessionID: input.SessionID, Status: "stopped"}, "webview session stopped")
}

func (h *Handler) session(id string) (webviewprotocol.Controller, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	controller, found := h.sessions[id]
	return controller, found
}

func (h *Handler) encode(request pluginprotocol.Request, response webviewprotocol.Response, message string) pluginprotocol.Response {
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("encode webview Organizer response"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: response.Status, Message: message, Payload: payload})
}

func decodeRequest(request pluginprotocol.Request, fallback webviewprotocol.Operation) (webviewprotocol.Request, error) {
	if len(request.Intent) == 0 {
		return webviewprotocol.Request{}, errors.New("webview intent is required")
	}
	var input webviewprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return webviewprotocol.Request{}, fmt.Errorf("decode webview intent: %w", err)
	}
	if strings.TrimSpace(input.RequestID) == "" {
		input.RequestID = request.RequestID
	}
	if strings.TrimSpace(input.SessionID) == "" {
		input.SessionID = firstNonEmpty(request.WorkerID, request.LoadID)
	}
	if input.Operation == "" {
		input.Operation = fallback
	}
	if err := input.Validate(); err != nil {
		return webviewprotocol.Request{}, err
	}
	return input, nil
}

func attachController(ctx context.Context, request webviewprotocol.Request) (webviewprotocol.Controller, error) {
	switch strings.ToLower(strings.TrimSpace(request.Adapter)) {
	case "cdp":
		options, err := cdp.DecodeOptions(request.Options)
		if err != nil {
			return nil, err
		}
		if options.Address == "" {
			options.Address = request.Address
		}
		if options.TargetURL == "" {
			options.TargetURL = request.TargetURL
		}
		return cdp.Attach(ctx, options)
	case "webscene":
		return webscene.AttachWithOptions(ctx, request.Address, request.Options)
	default:
		return nil, fmt.Errorf("unsupported webview adapter %q", request.Adapter)
	}
}

func (h *Handler) Close(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	sessions := make([]webviewprotocol.Controller, 0, len(h.sessions))
	for id, controller := range h.sessions {
		sessions = append(sessions, controller)
		delete(h.sessions, id)
	}
	h.mu.Unlock()
	var firstErr error
	for _, controller := range sessions {
		if err := controller.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
