package runtime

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
	"strconv"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

const DisplayEngineProviderAPIVersion = "interaction.engine/v1alpha1"

type DisplayEngineDescriptor struct {
	Adapter      string   `json:"adapter"`
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities"`
	Message      string   `json:"message,omitempty"`
}

type DisplayEngineSpec struct {
	Adapter string          `json:"adapter"`
	Source  string          `json:"source,omitempty"`
	Options json.RawMessage `json:"options,omitempty"`
}

type DisplayInteractionTargetEndpoint struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	URL      string `json:"url"`
}

type DisplayInteractionTarget struct {
	Kind      string                             `json:"kind"`
	Endpoints []DisplayInteractionTargetEndpoint `json:"endpoints,omitempty"`
	Handles   map[string]string                  `json:"handles,omitempty"`
}

func (t DisplayInteractionTarget) Endpoint(protocol string) (DisplayInteractionTargetEndpoint, bool) {
	protocol = strings.TrimSpace(protocol)
	for _, endpoint := range t.Endpoints {
		if endpoint.Protocol == protocol && strings.TrimSpace(endpoint.URL) != "" {
			return endpoint, true
		}
	}
	return DisplayInteractionTargetEndpoint{}, false
}

type DisplayEngineConnectRequest struct {
	APIVersion string                   `json:"apiVersion"`
	InstanceID string                   `json:"instanceId"`
	Engine     DisplayEngineSpec        `json:"engine"`
	Target     DisplayInteractionTarget `json:"target"`
}

// DisplayEngineLaunchRequest is retained as a source-compatible alias for the
// removed launch-oriented provider contract.
type DisplayEngineLaunchRequest = DisplayEngineConnectRequest

type DisplayEngineHealth struct {
	Status     string    `json:"status"`
	Message    string    `json:"message,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
}

type DisplayEngineInstance struct {
	APIVersion   string              `json:"apiVersion"`
	InstanceID   string              `json:"instanceId"`
	Adapter      string              `json:"adapter"`
	Status       string              `json:"status"`
	Health       DisplayEngineHealth `json:"health"`
	Capabilities []string            `json:"capabilities,omitempty"`
}

type DisplayEngineCallRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type DisplayEngineCallResponse struct {
	APIVersion string          `json:"apiVersion"`
	InstanceID string          `json:"instanceId"`
	Result     json.RawMessage `json:"result"`
}

// DisplayEngineWebRTCSignalParams is the provider-neutral call payload for
// forwarding SDP and ICE messages to an interaction engine instance.
type DisplayEngineWebRTCSignalParams struct {
	Message display.WebRTCSignalingMessage `json:"message"`
}

// DisplayEngineWebRTCSignalResult is accepted in singular or batched form by
// provider adapters; providers should return messages for the remote peer.
type DisplayEngineWebRTCSignalResult struct {
	Messages []display.WebRTCSignalingMessage `json:"messages,omitempty"`
	Message  *display.WebRTCSignalingMessage  `json:"message,omitempty"`
}

func (c *DisplayEngineProviderClient) SignalWebRTC(
	ctx context.Context,
	id string,
	message display.WebRTCSignalingMessage,
) ([]display.WebRTCSignalingMessage, error) {
	params, err := json.Marshal(DisplayEngineWebRTCSignalParams{Message: message})
	if err != nil {
		return nil, err
	}
	response, err := c.Call(ctx, id, DisplayEngineCallRequest{
		Method: "webrtc.signal",
		Params: params,
	})
	if err != nil {
		return nil, err
	}
	var result DisplayEngineWebRTCSignalResult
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

type DisplayEngineEvent struct {
	Cursor     string    `json:"cursor,omitempty"`
	Type       string    `json:"type"`
	Status     string    `json:"status,omitempty"`
	Message    string    `json:"message,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

type DisplayEngineEventBatch struct {
	APIVersion string               `json:"apiVersion"`
	InstanceID string               `json:"instanceId"`
	Events     []DisplayEngineEvent `json:"events"`
	Cursor     string               `json:"cursor"`
}

type DisplayEngineProviderClientConfig struct {
	BaseURL           string
	Token             string
	AllowInsecureHTTP bool
	HTTPClient        *http.Client
}

type DisplayEngineProviderClient struct {
	baseURL string
	token   string
	client  *http.Client
}

type DisplayEngineProviderHTTPError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *DisplayEngineProviderHTTPError) Error() string {
	return fmt.Sprintf("display engine provider %s: %s", e.Code, e.Message)
}

func NewDisplayEngineProviderClient(
	config DisplayEngineProviderClientConfig,
) (*DisplayEngineProviderClient, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" {
		return nil, errors.New("display engine provider base URL is invalid")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("display engine provider URL must use http or https")
	}
	if parsed.Scheme == "http" &&
		!config.AllowInsecureHTTP &&
		!isLoopbackProviderHost(parsed.Hostname()) {
		return nil, errors.New(
			"non-loopback display engine provider requires HTTPS or explicit private-network allowance",
		)
	}
	if strings.TrimSpace(config.Token) == "" {
		return nil, errors.New("display engine provider token is required")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 30 * time.Second,
		}
	} else {
		cloned := *client
		client = &cloned
	}
	if client.Timeout == 0 {
		client.Timeout = 30 * time.Second
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &DisplayEngineProviderClient{
		baseURL: baseURL,
		token:   config.Token,
		client:  client,
	}, nil
}

func (c *DisplayEngineProviderClient) Engines(
	ctx context.Context,
) ([]DisplayEngineDescriptor, error) {
	var response struct {
		APIVersion string                    `json:"apiVersion"`
		Engines    []DisplayEngineDescriptor `json:"engines"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/engines", nil, &response); err != nil {
		return nil, err
	}
	if response.APIVersion != DisplayEngineProviderAPIVersion {
		return nil, fmt.Errorf(
			"unsupported display engine provider version %q",
			response.APIVersion,
		)
	}
	return response.Engines, nil
}

func (c *DisplayEngineProviderClient) Connect(
	ctx context.Context,
	request DisplayEngineConnectRequest,
) (DisplayEngineInstance, error) {
	if request.APIVersion == "" {
		request.APIVersion = DisplayEngineProviderAPIVersion
	}
	var response DisplayEngineInstance
	if err := c.do(
		ctx,
		http.MethodPost,
		"/v1/instances",
		request,
		&response,
	); err != nil {
		return DisplayEngineInstance{}, err
	}
	return response, validateDisplayEngineInstance(response)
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
	var response DisplayEngineInstance
	if err := c.do(
		ctx,
		http.MethodGet,
		"/v1/instances/"+url.PathEscape(id),
		nil,
		&response,
	); err != nil {
		return DisplayEngineInstance{}, err
	}
	return response, validateDisplayEngineInstance(response)
}

func (c *DisplayEngineProviderClient) Stop(
	ctx context.Context,
	id string,
) error {
	return c.do(
		ctx,
		http.MethodDelete,
		"/v1/instances/"+url.PathEscape(id),
		nil,
		nil,
	)
}

func (c *DisplayEngineProviderClient) Disconnect(ctx context.Context, id string) error {
	return c.Stop(ctx, id)
}

func (c *DisplayEngineProviderClient) Call(
	ctx context.Context,
	id string,
	request DisplayEngineCallRequest,
) (DisplayEngineCallResponse, error) {
	var response DisplayEngineCallResponse
	if err := c.do(
		ctx,
		http.MethodPost,
		"/v1/instances/"+url.PathEscape(id)+"/call",
		request,
		&response,
	); err != nil {
		return DisplayEngineCallResponse{}, err
	}
	if response.APIVersion != DisplayEngineProviderAPIVersion || response.InstanceID != id {
		return DisplayEngineCallResponse{}, errors.New("display engine provider returned an invalid call response")
	}
	return response, nil
}

func (c *DisplayEngineProviderClient) Events(
	ctx context.Context,
	id string,
	after string,
	limit int,
) (DisplayEngineEventBatch, error) {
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
	var response DisplayEngineEventBatch
	if err := c.do(ctx, http.MethodGet, path, nil, &response); err != nil {
		return DisplayEngineEventBatch{}, err
	}
	if response.APIVersion != DisplayEngineProviderAPIVersion || response.InstanceID != id {
		return DisplayEngineEventBatch{}, errors.New("display engine provider returned an invalid event batch")
	}
	return response, nil
}

func (c *DisplayEngineProviderClient) do(
	ctx context.Context,
	method string,
	path string,
	input any,
	output any,
) error {
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(
		ctx,
		method,
		c.baseURL+path,
		body,
	)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("call display engine provider: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var providerError struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 64*1024)).
			Decode(&providerError)
		if providerError.Message == "" {
			providerError.Message = response.Status
		}
		return &DisplayEngineProviderHTTPError{
			StatusCode: response.StatusCode,
			Code:       providerError.Code,
			Message:    providerError.Message,
		}
	}
	if output == nil || response.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
		return nil
	}
	if err := json.NewDecoder(
		io.LimitReader(response.Body, 1024*1024),
	).Decode(output); err != nil {
		return fmt.Errorf("decode display engine provider response: %w", err)
	}
	return nil
}

func validateDisplayEngineInstance(value DisplayEngineInstance) error {
	if value.APIVersion != DisplayEngineProviderAPIVersion {
		return fmt.Errorf(
			"unsupported display engine instance version %q",
			value.APIVersion,
		)
	}
	if value.InstanceID == "" || value.Adapter == "" || value.Status == "" ||
		value.Health.Status == "" || value.Health.ObservedAt.IsZero() {
		return errors.New("display engine provider returned an incomplete instance")
	}
	return nil
}

func isLoopbackProviderHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
