// Package network defines the typed boundary for network observations owned by
// a Network Observer Organizer Package.
package network

import (
	"fmt"
	"net/url"
	"strings"
)

const Version = "xallet.network.v1"

const OperationProbe = "probe"

type Request struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
	Operation string `json:"operation"`
	URL       string `json:"url"`
}

type Response struct {
	Protocol      string `json:"protocol"`
	RequestID     string `json:"requestId"`
	OK            bool   `json:"ok"`
	Healthy       bool   `json:"healthy"`
	StatusCode    int    `json:"statusCode,omitempty"`
	LatencyMillis int64  `json:"latencyMillis,omitempty"`
	Message       string `json:"message,omitempty"`
	Error         string `json:"error,omitempty"`
}

func NewRequest(requestID, targetURL string) Request {
	return Request{Protocol: Version, RequestID: requestID, Operation: OperationProbe, URL: targetURL}
}

func (r Request) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported network protocol %q", r.Protocol)
	}
	if strings.TrimSpace(r.RequestID) == "" {
		return fmt.Errorf("network request id is required")
	}
	if r.Operation != OperationProbe {
		return fmt.Errorf("unsupported network operation %q", r.Operation)
	}
	parsed, err := url.Parse(strings.TrimSpace(r.URL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("network URL must be an absolute HTTP or HTTPS URL")
	}
	if parsed.User != nil {
		return fmt.Errorf("network URL must not contain credentials")
	}
	return nil
}

func (r Response) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported network response protocol %q", r.Protocol)
	}
	if strings.TrimSpace(r.RequestID) == "" {
		return fmt.Errorf("network response request id is required")
	}
	return nil
}
