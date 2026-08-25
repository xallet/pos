// Package interactionengine contains the provider-neutral HTTP client used
// only by the unconfigured development fallback for interaction-engine
// Organizer Packages. The selected Organizer Package owns this same provider
// transport in composed runtimes.
package interactionengine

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

	interactionprotocol "github.com/akive/xallet/backend/protocol/interaction"
)

const APIVersion = interactionprotocol.ProviderAPIVersion

type Descriptor = interactionprotocol.Descriptor
type Spec = interactionprotocol.Spec
type TargetEndpoint = interactionprotocol.TargetEndpoint
type Target = interactionprotocol.Target
type ConnectRequest = interactionprotocol.ConnectRequest
type Health = interactionprotocol.Health
type Instance = interactionprotocol.Instance
type CallRequest = interactionprotocol.CallRequest
type CallResponse = interactionprotocol.CallResponse
type Event = interactionprotocol.Event
type EventBatch = interactionprotocol.EventBatch

type Config struct {
	BaseURL           string
	Token             string
	AllowInsecureHTTP bool
	HTTPClient        *http.Client
}

type Client struct {
	baseURL string
	token   string
	client  *http.Client
}

type HTTPError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("interaction engine provider %s: %s", e.Code, e.Message)
}

func NewClient(config Config) (*Client, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" {
		return nil, errors.New("interaction engine provider base URL is invalid")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("interaction engine provider URL must use http or https")
	}
	if parsed.Scheme == "http" && !config.AllowInsecureHTTP && !isLoopbackHost(parsed.Hostname()) {
		return nil, errors.New("non-loopback interaction engine provider requires HTTPS or explicit private-network allowance")
	}
	if strings.TrimSpace(config.Token) == "" {
		return nil, errors.New("interaction engine provider token is required")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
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
	return &Client{baseURL: baseURL, token: config.Token, client: client}, nil
}

func (c *Client) Engines(ctx context.Context) ([]Descriptor, error) {
	var response struct {
		APIVersion string       `json:"apiVersion"`
		Engines    []Descriptor `json:"engines"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/engines", nil, &response); err != nil {
		return nil, err
	}
	if response.APIVersion != APIVersion {
		return nil, fmt.Errorf("unsupported interaction engine provider version %q", response.APIVersion)
	}
	return response.Engines, nil
}

func (c *Client) Connect(ctx context.Context, request ConnectRequest) (Instance, error) {
	if request.APIVersion == "" {
		request.APIVersion = APIVersion
	}
	var response Instance
	if err := c.do(ctx, http.MethodPost, "/v1/instances", request, &response); err != nil {
		return Instance{}, err
	}
	return response, validateInstance(response)
}

func (c *Client) Instance(ctx context.Context, id string) (Instance, error) {
	var response Instance
	if err := c.do(ctx, http.MethodGet, "/v1/instances/"+url.PathEscape(id), nil, &response); err != nil {
		return Instance{}, err
	}
	return response, validateInstance(response)
}

func (c *Client) Disconnect(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/instances/"+url.PathEscape(id), nil, nil)
}

func (c *Client) Call(ctx context.Context, id string, request CallRequest) (CallResponse, error) {
	var response CallResponse
	if err := c.do(ctx, http.MethodPost, "/v1/instances/"+url.PathEscape(id)+"/call", request, &response); err != nil {
		return CallResponse{}, err
	}
	if response.APIVersion != APIVersion || response.InstanceID != id {
		return CallResponse{}, errors.New("interaction engine provider returned an invalid call response")
	}
	return response, nil
}

func (c *Client) Events(ctx context.Context, id, after string, limit int) (EventBatch, error) {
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
	var response EventBatch
	if err := c.do(ctx, http.MethodGet, path, nil, &response); err != nil {
		return EventBatch{}, err
	}
	if response.APIVersion != APIVersion || response.InstanceID != id {
		return EventBatch{}, errors.New("interaction engine provider returned an invalid event batch")
	}
	return response, nil
}

func (c *Client) SignalWebRTC(ctx context.Context, id string, message interactionprotocol.WebRTCMessage) ([]interactionprotocol.WebRTCMessage, error) {
	params, err := json.Marshal(interactionprotocol.WebRTCSignal{Message: message})
	if err != nil {
		return nil, err
	}
	response, err := c.Call(ctx, id, CallRequest{Method: "webrtc.signal", Params: params})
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

func (c *Client) do(ctx context.Context, method, path string, input, output any) error {
	if ctx == nil {
		ctx = context.Background()
	}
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
		return &HTTPError{StatusCode: response.StatusCode, Code: providerError.Code, Message: providerError.Message}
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

func validateInstance(value Instance) error {
	if value.APIVersion != APIVersion {
		return fmt.Errorf("unsupported interaction engine instance version %q", value.APIVersion)
	}
	if value.InstanceID == "" || value.Adapter == "" || value.Status == "" || value.Health.Status == "" || value.Health.ObservedAt.IsZero() {
		return errors.New("interaction engine provider returned an incomplete instance")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
