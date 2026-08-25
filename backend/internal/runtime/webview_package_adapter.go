package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

const webviewOrganizerPackageID = "xallet.io/webview-organizer"

type packageWebviewController struct {
	plugin    PluginInvoker
	packageID string
	sessionID string
}

func newPackageWebviewController(plugin PluginInvoker, packageID, sessionID string) *packageWebviewController {
	if plugin == nil || strings.TrimSpace(packageID) == "" || strings.TrimSpace(sessionID) == "" {
		return nil
	}
	return &packageWebviewController{plugin: plugin, packageID: packageID, sessionID: sessionID}
}

func (c *packageWebviewController) Close(ctx context.Context) error {
	_, err := c.invoke(ctx, pluginprotocol.OperationRemove, webviewprotocol.Request{
		Protocol: webviewprotocol.Version, RequestID: c.sessionID + ":close", Operation: webviewprotocol.OperationClose,
		SessionID: c.sessionID,
	})
	return err
}

func (c *packageWebviewController) Capabilities(ctx context.Context) ([]webviewprotocol.Capability, error) {
	response, err := c.invoke(ctx, pluginprotocol.OperationObserve, webviewprotocol.Request{
		Protocol: webviewprotocol.Version, RequestID: c.sessionID + ":capabilities", Operation: webviewprotocol.OperationObserve,
		SessionID: c.sessionID,
	})
	return response.Capabilities, err
}

func (c *packageWebviewController) Observe(ctx context.Context, request webviewprotocol.ObserveRequest) (webviewprotocol.Observation, error) {
	response, err := c.invoke(ctx, pluginprotocol.OperationObserve, webviewprotocol.Request{
		Protocol: webviewprotocol.Version, RequestID: c.sessionID + ":observe", Operation: webviewprotocol.OperationObserve,
		SessionID: c.sessionID, Options: append(json.RawMessage(nil), request.Input...),
	})
	if err != nil || response.Observation == nil {
		if err == nil {
			err = errors.New("webview Organizer returned no observation")
		}
		return webviewprotocol.Observation{}, err
	}
	return *response.Observation, nil
}

func (c *packageWebviewController) Act(ctx context.Context, request webviewprotocol.ActionRequest) (webviewprotocol.ActionResult, error) {
	response, err := c.invoke(ctx, pluginprotocol.OperationApply, webviewprotocol.Request{
		Protocol: webviewprotocol.Version, RequestID: c.sessionID + ":act:" + request.Name, Operation: webviewprotocol.OperationAct,
		SessionID: c.sessionID, Action: &request,
	})
	if err != nil || response.Action == nil {
		if err == nil {
			err = errors.New("webview Organizer returned no action result")
		}
		return webviewprotocol.ActionResult{}, err
	}
	return *response.Action, nil
}

func (c *packageWebviewController) Events(ctx context.Context, request webviewprotocol.EventRequest) (webviewprotocol.EventBatch, error) {
	response, err := c.invoke(ctx, pluginprotocol.OperationObserve, webviewprotocol.Request{
		Protocol: webviewprotocol.Version, RequestID: c.sessionID + ":events", Operation: webviewprotocol.OperationEvents,
		SessionID: c.sessionID, Events: &request,
	})
	if err != nil || response.Events == nil {
		if err == nil {
			err = errors.New("webview Organizer returned no event batch")
		}
		return webviewprotocol.EventBatch{}, err
	}
	return *response.Events, nil
}

func (c *packageWebviewController) invoke(ctx context.Context, operation string, input webviewprotocol.Request) (webviewprotocol.Response, error) {
	if c == nil || c.plugin == nil {
		return webviewprotocol.Response{}, errors.New("webview Organizer Package is unavailable")
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return webviewprotocol.Response{}, fmt.Errorf("encode webview request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation, Kind: pluginprotocol.KindOrganizer, PackageID: c.packageID,
		Load: Manifest{ID: c.sessionID, ItemID: c.packageID}, Driver: &Driver{Component: "webview-organizer"},
		Intent: payload,
	}
	invocation, err = admitPackageInvocation(invocation, c.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return webviewprotocol.Response{}, err
	}
	result, err := c.plugin.Invoke(ctx, invocation)
	if err != nil {
		return webviewprotocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return webviewprotocol.Response{}, errors.New("webview Organizer returned an empty response")
	}
	var response webviewprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return webviewprotocol.Response{}, fmt.Errorf("decode webview response: %w", err)
	}
	if response.Protocol != webviewprotocol.Version || response.RequestID != input.RequestID || !response.OK {
		return webviewprotocol.Response{}, fmt.Errorf("webview Organizer response identity or status is invalid")
	}
	return response, nil
}

// AttachWebviewController uses the selected Webview Organizer Package when
// an explicit composition provides it. Direct CDP attachment remains only an
// unconfigured development fallback.
func (s *Supervisor) AttachWebviewController(ctx context.Context, target DisplayInteractionTarget, adapter string, rawOptions json.RawMessage) (webviewprotocol.Controller, error) {
	endpoint, ok := target.Endpoint("cdp")
	if !ok {
		return nil, fmt.Errorf("display target %q does not advertise a CDP endpoint", target.Kind)
	}
	sessionID := fmt.Sprintf("webview-%d", time.Now().UnixNano())
	request := webviewprotocol.Request{
		Protocol: webviewprotocol.Version, RequestID: sessionID + ":attach", Operation: webviewprotocol.OperationAttach,
		SessionID: sessionID, Adapter: strings.TrimSpace(adapter), Address: endpoint.URL, Options: append(json.RawMessage(nil), rawOptions...),
	}
	s.reconcileMu.Lock()
	packagePlugin := s.webviewPackage
	allowFallback := s.allowWebviewFallback.Load()
	s.reconcileMu.Unlock()
	if packagePlugin != nil {
		controller := newPackageWebviewController(packagePlugin, webviewOrganizerPackageID, sessionID)
		if controller == nil {
			return nil, errors.New("webview Organizer Package is not configured")
		}
		payload, err := json.Marshal(request)
		if err != nil {
			return nil, err
		}
		invocation := PluginInvocation{
			Operation: pluginprotocol.OperationApply, Kind: pluginprotocol.KindOrganizer,
			PackageID: webviewOrganizerPackageID, Load: Manifest{ID: sessionID, ItemID: webviewOrganizerPackageID},
			Driver: &Driver{Component: "webview-organizer"}, Intent: payload,
		}
		invocation, err = admitPackageInvocation(invocation, packagePlugin, packageprotocol.RoleOrganizer)
		if err != nil {
			return nil, err
		}
		result, err := packagePlugin.Invoke(ctx, invocation)
		if err != nil {
			return nil, err
		}
		if len(result.Payload) == 0 {
			return nil, errors.New("webview Organizer returned an empty attach response")
		}
		var response webviewprotocol.Response
		if err := json.Unmarshal(result.Payload, &response); err != nil {
			return nil, err
		}
		if response.Protocol != webviewprotocol.Version || response.RequestID != request.RequestID || !response.OK {
			return nil, errors.New("webview Organizer attach response is invalid")
		}
		return controller, nil
	}
	if !allowFallback {
		return nil, errors.New("webview Organizer Package is not selected")
	}
	if strings.EqualFold(strings.TrimSpace(adapter), "webscene") {
		return AttachWebSceneController(ctx, target, rawOptions)
	}
	return AttachCDPController(ctx, target, rawOptions)
}

type unavailableWebviewController struct{}

func (unavailableWebviewController) Close(context.Context) error {
	return errors.New("webview Organizer Package is unavailable")
}
func (unavailableWebviewController) Capabilities(context.Context) ([]webviewprotocol.Capability, error) {
	return nil, errors.New("webview Organizer Package is unavailable")
}
func (unavailableWebviewController) Observe(context.Context, webviewprotocol.ObserveRequest) (webviewprotocol.Observation, error) {
	return webviewprotocol.Observation{}, errors.New("webview Organizer Package is unavailable")
}
func (unavailableWebviewController) Act(context.Context, webviewprotocol.ActionRequest) (webviewprotocol.ActionResult, error) {
	return webviewprotocol.ActionResult{}, errors.New("webview Organizer Package is unavailable")
}

var _ webviewprotocol.Controller = (*packageWebviewController)(nil)
var _ webviewprotocol.EventController = (*packageWebviewController)(nil)
