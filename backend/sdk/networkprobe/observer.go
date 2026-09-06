// Package networkprobe contains the declared HTTP health-probe mechanics
// shared by the Network Observer Organizer Package and xalletd's unconfigured
// development fallback.
package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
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
	// The Host Broker authorizes the exact destination in the probe request.
	// Clone the client so a redirect cannot silently expand that authorization
	// to a different scheme, host, or port. Preserve the caller's redirect
	// policy after this Xallet boundary has been checked.
	if request == nil || request.URL == nil {
		return nil, errors.New("network request is required")
	}
	authorized := *request.URL
	bounded := *client
	redirectPolicy := client.CheckRedirect
	bounded.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next == nil || next.URL == nil || !sameAuthority(&authorized, next.URL) {
			return errors.New("network redirect changed the authorized destination")
		}
		if redirectPolicy != nil {
			return redirectPolicy(next, via)
		}
		return nil
	}
	return bounded.Do(request)
}

func sameAuthority(first, second *url.URL) bool {
	if first == nil || second == nil {
		return false
	}
	return strings.EqualFold(first.Scheme, second.Scheme) &&
		strings.EqualFold(first.Hostname(), second.Hostname()) &&
		effectivePort(first) == effectivePort(second)
}

func effectivePort(value *url.URL) string {
	if value == nil {
		return ""
	}
	if port := value.Port(); port != "" {
		return port
	}
	switch strings.ToLower(value.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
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
