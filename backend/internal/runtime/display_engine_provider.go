package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/akive/xallet/backend/internal/display"
	interactionprotocol "github.com/akive/xallet/backend/protocol/interaction"
	interactionengine "github.com/akive/xallet/backend/sdk/interactionengine"
)

const DisplayEngineProviderAPIVersion = interactionengine.APIVersion

// These aliases preserve the runtime-facing names while making the public
// interaction-engine SDK the owner of the provider contract and HTTP client.
type DisplayEngineDescriptor = interactionengine.Descriptor
type DisplayEngineSpec = interactionengine.Spec
type DisplayInteractionTargetEndpoint = interactionengine.TargetEndpoint
type DisplayInteractionTarget = interactionengine.Target
type DisplayEngineConnectRequest = interactionengine.ConnectRequest

// DisplayEngineLaunchRequest is retained as a source-compatible alias for the
// removed launch-oriented provider contract.
type DisplayEngineLaunchRequest = DisplayEngineConnectRequest

type DisplayEngineHealth = interactionengine.Health
type DisplayEngineInstance = interactionengine.Instance
type DisplayEngineCallRequest = interactionengine.CallRequest
type DisplayEngineCallResponse = interactionengine.CallResponse
type DisplayEngineEvent = interactionengine.Event
type DisplayEngineEventBatch = interactionengine.EventBatch
type DisplayEngineProviderHTTPError = interactionengine.HTTPError

// DisplayEngineWebRTCSignalParams is retained for runtime tests and the
// internal display representation. The public SDK uses protocol.WebRTCMessage
// so it does not depend on backend/internal.
type DisplayEngineWebRTCSignalParams struct {
	Message display.WebRTCSignalingMessage `json:"message"`
}

// DisplayEngineWebRTCSignalResult is retained for runtime-facing callers that
// use the richer internal display validation rules.
type DisplayEngineWebRTCSignalResult struct {
	Messages []display.WebRTCSignalingMessage `json:"messages,omitempty"`
	Message  *display.WebRTCSignalingMessage  `json:"message,omitempty"`
}

type DisplayEngineProviderClientConfig struct {
	BaseURL           string
	Token             string
	AllowInsecureHTTP bool
	HTTPClient        *http.Client
}

// DisplayEngineProviderClient is the development-only direct fallback. The
// selected interaction-engine Organizer Package is authoritative in a normal
// composition; this adapter exists only where fallback is explicitly enabled.
type DisplayEngineProviderClient struct {
	client *interactionengine.Client
}

func NewDisplayEngineProviderClient(
	config DisplayEngineProviderClientConfig,
) (*DisplayEngineProviderClient, error) {
	client, err := interactionengine.NewClient(interactionengine.Config{
		BaseURL:           config.BaseURL,
		Token:             config.Token,
		AllowInsecureHTTP: config.AllowInsecureHTTP,
		HTTPClient:        config.HTTPClient,
	})
	if err != nil {
		return nil, err
	}
	return &DisplayEngineProviderClient{client: client}, nil
}

func (c *DisplayEngineProviderClient) Engines(
	ctx context.Context,
) ([]DisplayEngineDescriptor, error) {
	return c.client.Engines(ctx)
}

func (c *DisplayEngineProviderClient) Connect(
	ctx context.Context,
	request DisplayEngineConnectRequest,
) (DisplayEngineInstance, error) {
	return c.client.Connect(ctx, request)
}

// Launch is retained as a source-compatible alias while callers migrate to
// the interaction provider's connect terminology.
func (c *DisplayEngineProviderClient) Launch(
	ctx context.Context,
	request DisplayEngineConnectRequest,
) (DisplayEngineInstance, error) {
	return c.Connect(ctx, request)
}

func (c *DisplayEngineProviderClient) Instance(
	ctx context.Context,
	id string,
) (DisplayEngineInstance, error) {
	return c.client.Instance(ctx, id)
}

func (c *DisplayEngineProviderClient) Stop(
	ctx context.Context,
	id string,
) error {
	return c.client.Disconnect(ctx, id)
}

func (c *DisplayEngineProviderClient) Disconnect(
	ctx context.Context,
	id string,
) error {
	return c.client.Disconnect(ctx, id)
}

func (c *DisplayEngineProviderClient) Call(
	ctx context.Context,
	id string,
	request DisplayEngineCallRequest,
) (DisplayEngineCallResponse, error) {
	return c.client.Call(ctx, id, request)
}

func (c *DisplayEngineProviderClient) Events(
	ctx context.Context,
	id string,
	after string,
	limit int,
) (DisplayEngineEventBatch, error) {
	return c.client.Events(ctx, id, after, limit)
}

func (c *DisplayEngineProviderClient) SignalWebRTC(
	ctx context.Context,
	id string,
	message display.WebRTCSignalingMessage,
) ([]display.WebRTCSignalingMessage, error) {
	value := interactionprotocol.WebRTCMessage{
		Type:      string(message.Type),
		SessionID: message.SessionID,
		From:      message.From,
		To:        message.To,
		Payload:   append(json.RawMessage(nil), message.Payload...),
		SentAt:    message.SentAt,
	}
	values, err := c.client.SignalWebRTC(ctx, id, value)
	if err != nil {
		return nil, err
	}
	result := make([]display.WebRTCSignalingMessage, 0, len(values))
	for _, item := range values {
		candidate := display.WebRTCSignalingMessage{
			Type:      display.WebRTCMessageType(item.Type),
			SessionID: item.SessionID,
			From:      item.From,
			To:        item.To,
			Payload:   append(json.RawMessage(nil), item.Payload...),
			SentAt:    item.SentAt,
		}
		if err := candidate.Validate(); err != nil {
			return nil, fmt.Errorf("provider returned invalid WebRTC message: %w", err)
		}
		result = append(result, candidate)
	}
	return result, nil
}

var _ DisplayEngineProvider = (*DisplayEngineProviderClient)(nil)
