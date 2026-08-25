package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	interactionprotocol "github.com/akive/xallet/backend/protocol/interaction"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const interactionEngineOrganizerPackageID = "xallet.io/interaction-engine-organizer"

// DisplayEngineProvider is the runtime-facing provider boundary. Both the
// scoped Organizer Package and the development-only direct client implement
// it, so display session code does not know which transport is active.
type DisplayEngineProvider interface {
	Engines(context.Context) ([]DisplayEngineDescriptor, error)
	Connect(context.Context, DisplayEngineConnectRequest) (DisplayEngineInstance, error)
	Instance(context.Context, string) (DisplayEngineInstance, error)
	Disconnect(context.Context, string) error
	Call(context.Context, string, DisplayEngineCallRequest) (DisplayEngineCallResponse, error)
	Events(context.Context, string, string, int) (DisplayEngineEventBatch, error)
	SignalWebRTC(context.Context, string, display.WebRTCSignalingMessage) ([]display.WebRTCSignalingMessage, error)
}

type packageInteractionEngineProvider struct {
	plugin           PluginInvoker
	packageID        string
	baseURL          string
	tokenEnvironment string
}

func newPackageInteractionEngineProvider(plugin PluginInvoker, packageID, baseURL, tokenEnvironment string) DisplayEngineProvider {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageInteractionEngineProvider{
		plugin: plugin, packageID: packageID,
		baseURL: strings.TrimSpace(baseURL), tokenEnvironment: strings.TrimSpace(tokenEnvironment),
	}
}

func (p *packageInteractionEngineProvider) Engines(ctx context.Context) ([]DisplayEngineDescriptor, error) {
	response, err := p.invoke(ctx, pluginprotocol.OperationObserve, interactionprotocol.NewRequest("interaction:discover", interactionprotocol.OperationDiscover, p.baseURL))
	if err != nil {
		return nil, err
	}
	return displayEngineDescriptors(response.Engines), nil
}

func (p *packageInteractionEngineProvider) Connect(ctx context.Context, request DisplayEngineConnectRequest) (DisplayEngineInstance, error) {
	action := interactionprotocol.NewRequest("interaction:connect:"+request.InstanceID, interactionprotocol.OperationConnect, p.baseURL)
	action.TokenEnvironment = p.tokenEnvironment
	action.Connect = &interactionprotocol.ConnectRequest{
		APIVersion: request.APIVersion, InstanceID: request.InstanceID,
		Engine: interactionprotocol.Spec{Adapter: request.Engine.Adapter, Source: request.Engine.Source, Options: append(json.RawMessage(nil), request.Engine.Options...)},
		Target: interactionprotocol.Target{Kind: request.Target.Kind, Handles: cloneInteractionStringMap(request.Target.Handles)},
	}
	action.Connect.Target.Endpoints = make([]interactionprotocol.TargetEndpoint, 0, len(request.Target.Endpoints))
	for _, endpoint := range request.Target.Endpoints {
		action.Connect.Target.Endpoints = append(action.Connect.Target.Endpoints, interactionprotocol.TargetEndpoint{Name: endpoint.Name, Protocol: endpoint.Protocol, URL: endpoint.URL})
	}
	response, err := p.invoke(ctx, pluginprotocol.OperationApply, action)
	if err != nil {
		return DisplayEngineInstance{}, err
	}
	if response.Instance == nil {
		return DisplayEngineInstance{}, errors.New("interaction engine Organizer Package returned no instance")
	}
	return displayEngineInstance(*response.Instance), nil
}

func (p *packageInteractionEngineProvider) Instance(ctx context.Context, id string) (DisplayEngineInstance, error) {
	action := interactionprotocol.NewRequest("interaction:instance:"+id, interactionprotocol.OperationInstance, p.baseURL)
	action.TokenEnvironment, action.InstanceID = p.tokenEnvironment, id
	response, err := p.invoke(ctx, pluginprotocol.OperationObserve, action)
	if err != nil {
		return DisplayEngineInstance{}, err
	}
	if response.Instance == nil {
		return DisplayEngineInstance{}, errors.New("interaction engine Organizer Package returned no instance")
	}
	return displayEngineInstance(*response.Instance), nil
}

func (p *packageInteractionEngineProvider) Disconnect(ctx context.Context, id string) error {
	action := interactionprotocol.NewRequest("interaction:disconnect:"+id, interactionprotocol.OperationDisconnect, p.baseURL)
	action.TokenEnvironment, action.InstanceID = p.tokenEnvironment, id
	_, err := p.invoke(ctx, pluginprotocol.OperationRemove, action)
	return err
}

func (p *packageInteractionEngineProvider) Call(ctx context.Context, id string, request DisplayEngineCallRequest) (DisplayEngineCallResponse, error) {
	action := interactionprotocol.NewRequest("interaction:call:"+id, interactionprotocol.OperationCall, p.baseURL)
	action.TokenEnvironment, action.InstanceID = p.tokenEnvironment, id
	action.Call = &interactionprotocol.CallRequest{Method: request.Method, Params: append(json.RawMessage(nil), request.Params...)}
	response, err := p.invoke(ctx, pluginprotocol.OperationApply, action)
	if err != nil {
		return DisplayEngineCallResponse{}, err
	}
	if response.Call == nil {
		return DisplayEngineCallResponse{}, errors.New("interaction engine Organizer Package returned no call response")
	}
	return displayEngineCallResponse(*response.Call), nil
}

func (p *packageInteractionEngineProvider) Events(ctx context.Context, id, after string, limit int) (DisplayEngineEventBatch, error) {
	action := interactionprotocol.NewRequest("interaction:events:"+id, interactionprotocol.OperationEvents, p.baseURL)
	action.TokenEnvironment, action.InstanceID, action.After, action.Limit = p.tokenEnvironment, id, after, limit
	response, err := p.invoke(ctx, pluginprotocol.OperationObserve, action)
	if err != nil {
		return DisplayEngineEventBatch{}, err
	}
	if response.Events == nil {
		return DisplayEngineEventBatch{}, errors.New("interaction engine Organizer Package returned no event batch")
	}
	return displayEngineEventBatch(*response.Events), nil
}

func (p *packageInteractionEngineProvider) SignalWebRTC(ctx context.Context, id string, message display.WebRTCSignalingMessage) ([]display.WebRTCSignalingMessage, error) {
	action := interactionprotocol.NewRequest("interaction:signal:"+id, interactionprotocol.OperationSignal, p.baseURL)
	action.TokenEnvironment, action.InstanceID = p.tokenEnvironment, id
	action.Signal = &interactionprotocol.WebRTCSignal{Message: interactionprotocol.WebRTCMessage{
		Type: string(message.Type), SessionID: message.SessionID, From: message.From, To: message.To,
		Payload: append(json.RawMessage(nil), message.Payload...), SentAt: message.SentAt,
	}}
	response, err := p.invoke(ctx, pluginprotocol.OperationApply, action)
	if err != nil {
		return nil, err
	}
	messages := make([]display.WebRTCSignalingMessage, 0, len(response.Messages))
	for _, value := range response.Messages {
		messageType := display.WebRTCMessageType(value.Type)
		candidate := display.WebRTCSignalingMessage{Type: messageType, SessionID: value.SessionID, From: value.From, To: value.To, Payload: append(json.RawMessage(nil), value.Payload...), SentAt: value.SentAt}
		if err := candidate.Validate(); err != nil {
			return nil, fmt.Errorf("interaction engine Organizer Package returned invalid WebRTC message: %w", err)
		}
		messages = append(messages, candidate)
	}
	return messages, nil
}

func (p *packageInteractionEngineProvider) invoke(ctx context.Context, operation string, action interactionprotocol.Request) (interactionprotocol.Response, error) {
	actionPayload, err := json.Marshal(action)
	if err != nil {
		return interactionprotocol.Response{}, fmt.Errorf("encode interaction engine Package request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation, Kind: pluginprotocol.KindOrganizer, PackageID: p.packageID,
		Load:   Manifest{ID: action.RequestID, ItemID: p.packageID},
		Driver: &Driver{Component: "interaction-engine-organizer"}, Intent: actionPayload,
	}
	invocation, admissionErr := admitPackageInvocation(invocation, p.plugin, packageprotocol.RoleOrganizer)
	if admissionErr != nil {
		return interactionprotocol.Response{}, admissionErr
	}
	result, invokeErr := p.plugin.Invoke(ctx, invocation)
	var response interactionprotocol.Response
	if len(result.Payload) > 0 {
		if decodeErr := json.Unmarshal(result.Payload, &response); decodeErr != nil && invokeErr == nil {
			return interactionprotocol.Response{}, fmt.Errorf("decode interaction engine Package response: %w", decodeErr)
		}
	}
	if invokeErr != nil {
		if response.StatusCode > 0 {
			return response, &DisplayEngineProviderHTTPError{StatusCode: response.StatusCode, Code: response.ErrorCode, Message: response.Error}
		}
		return response, invokeErr
	}
	if response.Protocol != interactionprotocol.Version || response.RequestID != action.RequestID {
		return response, errors.New("interaction engine Package response identity does not match request")
	}
	if !response.OK {
		return response, fmt.Errorf("interaction engine Organizer Package failed: %s", firstNonEmpty(response.Error, "provider request failed"))
	}
	return response, nil
}

func displayEngineDescriptors(values []interactionprotocol.Descriptor) []DisplayEngineDescriptor {
	result := make([]DisplayEngineDescriptor, 0, len(values))
	for _, value := range values {
		result = append(result, DisplayEngineDescriptor{Adapter: value.Adapter, Available: value.Available, Capabilities: append([]string(nil), value.Capabilities...), Message: value.Message})
	}
	return result
}

func displayEngineInstance(value interactionprotocol.Instance) DisplayEngineInstance {
	return DisplayEngineInstance{APIVersion: value.APIVersion, InstanceID: value.InstanceID, Adapter: value.Adapter, Status: value.Status, Health: DisplayEngineHealth{Status: value.Health.Status, Message: value.Health.Message, ObservedAt: value.Health.ObservedAt}, Capabilities: append([]string(nil), value.Capabilities...)}
}

func displayEngineCallResponse(value interactionprotocol.CallResponse) DisplayEngineCallResponse {
	return DisplayEngineCallResponse{APIVersion: value.APIVersion, InstanceID: value.InstanceID, Result: append(json.RawMessage(nil), value.Result...)}
}

func displayEngineEventBatch(value interactionprotocol.EventBatch) DisplayEngineEventBatch {
	result := DisplayEngineEventBatch{APIVersion: value.APIVersion, InstanceID: value.InstanceID, Cursor: value.Cursor, Events: make([]DisplayEngineEvent, 0, len(value.Events))}
	for _, event := range value.Events {
		result.Events = append(result.Events, DisplayEngineEvent{Cursor: event.Cursor, Type: event.Type, Status: event.Status, Message: event.Message, OccurredAt: event.OccurredAt})
	}
	return result
}

func cloneInteractionStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func (s *Supervisor) interactionEngineProvider(baseURL, tokenEnvironment string, httpClient *http.Client) (DisplayEngineProvider, error) {
	if s != nil && s.interactionEnginePackage != nil {
		provider := newPackageInteractionEngineProvider(s.interactionEnginePackage, s.interactionEnginePackageID, baseURL, tokenEnvironment)
		if provider != nil {
			return provider, nil
		}
	}
	if s == nil || !s.allowInteractionEngineFallback.Load() {
		return nil, errors.New("interaction engine Organizer Package is not selected")
	}
	token := os.Getenv(strings.TrimSpace(tokenEnvironment))
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("display provider token environment %s is not set", tokenEnvironment)
	}
	return NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{BaseURL: baseURL, Token: token, HTTPClient: httpClient})
}

var _ DisplayEngineProvider = (*DisplayEngineProviderClient)(nil)
var _ DisplayEngineProvider = (*packageInteractionEngineProvider)(nil)
