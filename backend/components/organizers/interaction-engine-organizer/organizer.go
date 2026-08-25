// Package interactionengineorganizer is the scoped Organizer Package that
// talks to provider-neutral interaction engine APIs.
package interactionengineorganizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	interactionprotocol "github.com/akive/xallet/backend/protocol/interaction"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const (
	DefaultPluginID         = "xallet.io/interaction-engine-organizer"
	DefaultPluginVersion    = "0.1.0"
	DefaultTokenEnvironment = "XALLET_DISPLAY_PROVIDER_TOKEN"
)

type LookupEnv func(string) (string, bool)

type Config struct {
	PluginID          string
	Version           string
	Token             string
	TokenEnvironment  string
	AllowInsecureHTTP bool
	HTTPClient        *http.Client
	LookupEnv         LookupEnv
}

type Handler struct{ config Config }

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if strings.TrimSpace(config.TokenEnvironment) == "" {
		config.TokenEnvironment = DefaultTokenEnvironment
	}
	if config.LookupEnv == nil {
		config.LookupEnv = os.LookupEnv
	}
	return Handler{config: config}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

func (h Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("interaction engine Organizer supports Organizer operations, not %s", request.Kind))
	}
	if request.Operation == pluginprotocol.OperationHealth {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "interaction engine Organizer is ready"})
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	var action interactionprotocol.Request
	if err := json.Unmarshal(request.Intent, &action); err != nil {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("decode interaction engine request: %w", err))
	}
	if strings.TrimSpace(action.RequestID) == "" {
		action.RequestID = request.RequestID
	}
	if err := action.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if expected := pluginOperation(action.Operation); expected != request.Operation {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("interaction operation %q requires plugin operation %q", action.Operation, expected))
	}
	value, err := h.execute(ctx, action)
	if err != nil {
		value.OK = false
		value.Error = err.Error()
		var providerErr *providerHTTPError
		if errors.As(err, &providerErr) {
			value.ErrorCode = providerErr.Code
			value.StatusCode = providerErr.StatusCode
		}
		raw, marshalErr := json.Marshal(value)
		if marshalErr != nil {
			return pluginprotocol.ErrorResponse(request, errors.New("encode interaction engine error"))
		}
		return pluginprotocol.Response{
			Protocol: pluginprotocol.Version, RequestID: request.RequestID,
			Error: err.Error(), Result: &pluginprotocol.Result{Status: "failed", Payload: raw},
		}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("encode interaction engine response"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "complete", Payload: raw})
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityHealth},
		Provides:     []string{"interaction.engine.provider"},
		Permissions:  []string{"network", "secret:" + h.config.TokenEnvironment},
		SecretRefs:   []packageprotocol.SecretReference{{Name: h.config.TokenEnvironment, Capability: pluginprotocol.OperationApply}},
	}
}

func pluginOperation(operation string) string {
	switch operation {
	case interactionprotocol.OperationDiscover, interactionprotocol.OperationInstance, interactionprotocol.OperationEvents:
		return pluginprotocol.OperationObserve
	case interactionprotocol.OperationConnect, interactionprotocol.OperationCall, interactionprotocol.OperationSignal:
		return pluginprotocol.OperationApply
	case interactionprotocol.OperationDisconnect:
		return pluginprotocol.OperationRemove
	default:
		return ""
	}
}

func (h Handler) execute(ctx context.Context, action interactionprotocol.Request) (interactionprotocol.Response, error) {
	client, err := h.client(action)
	if err != nil {
		return interactionprotocol.Response{Protocol: interactionprotocol.Version, RequestID: action.RequestID}, err
	}
	response := interactionprotocol.Response{Protocol: interactionprotocol.Version, RequestID: action.RequestID, OK: true}
	switch action.Operation {
	case interactionprotocol.OperationDiscover:
		response.Engines, err = client.engines(ctx)
	case interactionprotocol.OperationConnect:
		value, callErr := client.connect(ctx, *action.Connect)
		err = callErr
		if err == nil {
			response.Instance = &value
		}
	case interactionprotocol.OperationInstance:
		value, callErr := client.instance(ctx, action.InstanceID)
		err = callErr
		if err == nil {
			response.Instance = &value
		}
	case interactionprotocol.OperationDisconnect:
		err = client.disconnect(ctx, action.InstanceID)
	case interactionprotocol.OperationCall:
		value, callErr := client.call(ctx, action.InstanceID, *action.Call)
		err = callErr
		if err == nil {
			response.Call = &value
		}
	case interactionprotocol.OperationEvents:
		value, callErr := client.events(ctx, action.InstanceID, action.After, action.Limit)
		err = callErr
		if err == nil {
			response.Events = &value
		}
	case interactionprotocol.OperationSignal:
		value, callErr := client.signal(ctx, action.InstanceID, action.Signal.Message)
		err = callErr
		if err == nil {
			response.Messages = value
		}
	}
	return response, err
}

func (h Handler) client(action interactionprotocol.Request) (*providerClient, error) {
	token := strings.TrimSpace(h.config.Token)
	environment := strings.TrimSpace(action.TokenEnvironment)
	if environment == "" {
		environment = h.config.TokenEnvironment
	}
	if token == "" {
		token, _ = h.config.LookupEnv(environment)
	}
	return newProviderClient(providerClientConfig{
		BaseURL: action.ProviderURL, Token: token, AllowInsecureHTTP: h.config.AllowInsecureHTTP,
		HTTPClient: h.config.HTTPClient,
	})
}

type providerClientConfig struct {
	BaseURL           string
	Token             string
	AllowInsecureHTTP bool
	HTTPClient        *http.Client
}

type providerClient struct {
	baseURL string
	token   string
	client  *http.Client
}

type providerHTTPError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *providerHTTPError) Error() string {
	return fmt.Sprintf("interaction engine provider %s: %s", e.Code, e.Message)
}

func newProviderClient(config providerClientConfig) (*providerClient, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" {
		return nil, errors.New("interaction engine provider base URL is invalid")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("interaction engine provider URL must use http or https")
	}
	if parsed.Scheme == "http" && !config.AllowInsecureHTTP && !isLoopback(parsed.Hostname()) {
		return nil, errors.New("non-loopback interaction engine provider requires HTTPS or explicit private-network allowance")
	}
	if strings.TrimSpace(config.Token) == "" {
		return nil, errors.New("interaction engine provider token is required")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	} else {
		clone := *client
		client = &clone
	}
	if client.Timeout == 0 {
		client.Timeout = 30 * time.Second
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &providerClient{baseURL: baseURL, token: config.Token, client: client}, nil
}

func (c *providerClient) engines(ctx context.Context) ([]interactionprotocol.Descriptor, error) {
	var response struct {
		APIVersion string                           `json:"apiVersion"`
		Engines    []interactionprotocol.Descriptor `json:"engines"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/engines", nil, &response); err != nil {
		return nil, err
	}
	if response.APIVersion != interactionprotocol.ProviderAPIVersion {
		return nil, fmt.Errorf("unsupported interaction engine provider version %q", response.APIVersion)
	}
	return response.Engines, nil
}

func (c *providerClient) connect(ctx context.Context, request interactionprotocol.ConnectRequest) (interactionprotocol.Instance, error) {
	if request.APIVersion == "" {
		request.APIVersion = interactionprotocol.ProviderAPIVersion
	}
	var response interactionprotocol.Instance
	if err := c.do(ctx, http.MethodPost, "/v1/instances", request, &response); err != nil {
		return interactionprotocol.Instance{}, err
	}
	return response, validateInstance(response)
}

func (c *providerClient) instance(ctx context.Context, id string) (interactionprotocol.Instance, error) {
	var response interactionprotocol.Instance
	if err := c.do(ctx, http.MethodGet, "/v1/instances/"+url.PathEscape(id), nil, &response); err != nil {
		return interactionprotocol.Instance{}, err
	}
	return response, validateInstance(response)
}

func (c *providerClient) disconnect(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/instances/"+url.PathEscape(id), nil, nil)
}

func (c *providerClient) call(ctx context.Context, id string, request interactionprotocol.CallRequest) (interactionprotocol.CallResponse, error) {
	var response interactionprotocol.CallResponse
	if err := c.do(ctx, http.MethodPost, "/v1/instances/"+url.PathEscape(id)+"/call", request, &response); err != nil {
		return interactionprotocol.CallResponse{}, err
	}
	if response.APIVersion != interactionprotocol.ProviderAPIVersion || response.InstanceID != id {
		return interactionprotocol.CallResponse{}, errors.New("interaction engine provider returned an invalid call response")
	}
	return response, nil
}

func (c *providerClient) events(ctx context.Context, id, after string, limit int) (interactionprotocol.EventBatch, error) {
	query := url.Values{}
	if after != "" {
		query.Set("after", after)
	}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	path := "/v1/instances/" + url.PathEscape(id) + "/events"
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var response interactionprotocol.EventBatch
	if err := c.do(ctx, http.MethodGet, path, nil, &response); err != nil {
		return interactionprotocol.EventBatch{}, err
	}
	if response.APIVersion != interactionprotocol.ProviderAPIVersion || response.InstanceID != id {
		return interactionprotocol.EventBatch{}, errors.New("interaction engine provider returned an invalid event batch")
	}
	return response, nil
}

func (c *providerClient) signal(ctx context.Context, id string, message interactionprotocol.WebRTCMessage) ([]interactionprotocol.WebRTCMessage, error) {
	params, err := json.Marshal(interactionprotocol.WebRTCSignal{Message: message})
	if err != nil {
		return nil, err
	}
	response, err := c.call(ctx, id, interactionprotocol.CallRequest{Method: "webrtc.signal", Params: params})
	if err != nil {
		return nil, err
	}
	var result struct {
		Messages []interactionprotocol.WebRTCMessage `json:"messages,omitempty"`
		Message  *interactionprotocol.WebRTCMessage  `json:"message,omitempty"`
	}
	if err := json.Unmarshal(response.Result, &result); err != nil {
		return nil, fmt.Errorf("decode WebRTC provider result: %w", err)
	}
	if result.Message != nil {
		result.Messages = append(result.Messages, *result.Message)
	}
	for _, item := range result.Messages {
		if err := item.Validate(); err != nil {
			return nil, fmt.Errorf("provider returned invalid WebRTC message: %w", err)
		}
	}
	return result.Messages, nil
}

func (c *providerClient) do(ctx context.Context, method, path string, input, output any) error {
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("call interaction engine provider: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var providerError struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 64*1024)).Decode(&providerError)
		if providerError.Message == "" {
			providerError.Message = response.Status
		}
		return &providerHTTPError{StatusCode: response.StatusCode, Code: providerError.Code, Message: providerError.Message}
	}
	if output == nil || response.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1024*1024)).Decode(output); err != nil {
		return fmt.Errorf("decode interaction engine provider response: %w", err)
	}
	return nil
}

func validateInstance(value interactionprotocol.Instance) error {
	if value.APIVersion != interactionprotocol.ProviderAPIVersion {
		return fmt.Errorf("unsupported interaction engine instance version %q", value.APIVersion)
	}
	if value.InstanceID == "" || value.Adapter == "" || value.Status == "" || value.Health.Status == "" || value.Health.ObservedAt.IsZero() {
		return errors.New("interaction engine provider returned an incomplete instance")
	}
	return nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
