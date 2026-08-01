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
	"strings"
	"time"
)

const DisplayEngineProviderAPIVersion = "jangolova.engine/v1alpha1"

type DisplayEngineDescriptor struct {
	Adapter      string   `json:"adapter"`
	Capabilities []string `json:"capabilities"`
}

type DisplayEngineSpec struct {
	Adapter string          `json:"adapter"`
	Source  string          `json:"source,omitempty"`
	Options json.RawMessage `json:"options,omitempty"`
}

type DisplayEngineLaunchRequest struct {
	APIVersion  string            `json:"apiVersion"`
	InstanceID  string            `json:"instanceId"`
	Engine      DisplayEngineSpec `json:"engine"`
	Environment map[string]string `json:"environment,omitempty"`
}

type DisplayEngineEndpoint struct {
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	URL        string `json:"url,omitempty"`
	TargetPort int    `json:"targetPort,omitempty"`
	Visibility string `json:"visibility"`
}

type DisplayEngineInstance struct {
	APIVersion string                  `json:"apiVersion"`
	InstanceID string                  `json:"instanceId"`
	Adapter    string                  `json:"adapter"`
	Status     string                  `json:"status"`
	Endpoints  []DisplayEngineEndpoint `json:"endpoints"`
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

func (c *DisplayEngineProviderClient) Launch(
	ctx context.Context,
	request DisplayEngineLaunchRequest,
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
		return fmt.Errorf(
			"display engine provider %s: %s",
			providerError.Code,
			providerError.Message,
		)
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
	if value.InstanceID == "" || value.Adapter == "" || value.Status == "" {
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
