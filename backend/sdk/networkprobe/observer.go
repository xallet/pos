// Package networkprobe contains the declared HTTP health-probe mechanics
// shared by the Network Observer Organizer Package and xalletd's unconfigured
// development fallback.
package networkprobe

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	networkprotocol "github.com/akive/xallet/backend/protocol/network"
)

type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

type NativeHTTPClient struct {
	Client *http.Client
}

func (c NativeHTTPClient) Do(request *http.Request) (*http.Response, error) {
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(request)
}

type Config struct {
	Client HTTPClient
	Now    func() time.Time
}

type Probe struct{ config Config }

func New(config Config) Probe {
	if config.Client == nil {
		config.Client = NativeHTTPClient{Client: &http.Client{Timeout: 3 * time.Second}}
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	return Probe{config: config}
}

func (p Probe) Observe(ctx context.Context, input networkprotocol.Request) (networkprotocol.Response, error) {
	if err := input.Validate(); err != nil {
		return networkprotocol.Response{}, err
	}
	started := p.config.Now()
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, input.URL, nil)
	if err != nil {
		return networkprotocol.Response{}, fmt.Errorf("network observation URL is invalid: %w", err)
	}
	response, err := p.config.Client.Do(httpRequest)
	if err != nil {
		return networkprotocol.Response{
			Protocol: networkprotocol.Version, RequestID: input.RequestID, OK: true,
			Healthy: false, Message: "HTTP network probe failed",
		}, nil
	}
	if response == nil {
		return networkprotocol.Response{
			Protocol: networkprotocol.Version, RequestID: input.RequestID, OK: true,
			Healthy: false, Message: "HTTP network probe returned no response",
		}, nil
	}
	if response.Body != nil {
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
	}
	healthy := response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusBadRequest
	return networkprotocol.Response{
		Protocol: networkprotocol.Version, RequestID: input.RequestID, OK: true, Healthy: healthy,
		StatusCode: response.StatusCode, LatencyMillis: p.config.Now().Sub(started).Milliseconds(),
		Message: message(healthy, response.StatusCode),
	}, nil
}

func message(healthy bool, statusCode int) string {
	if healthy {
		return "HTTP network probe passed"
	}
	return fmt.Sprintf("HTTP network probe returned %d", statusCode)
}
