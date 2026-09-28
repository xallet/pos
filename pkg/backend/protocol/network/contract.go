// Package network defines the typed boundary for network observations owned by
// a Network Observer Organizer Package.
package network

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

const Version = "xallet.network.v1"

const (
	// OperationProbe is the declared HTTP(S) observation operation retained for
	// existing xallet.network.v1 callers.
	OperationProbe = "probe"
	// OperationProbeTCP observes one exact TCP endpoint. The endpoint is
	// separately bound to a Host Broker permit; the response never exposes it.
	OperationProbeTCP = "probe.tcp"
)

type Request struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
	Operation string `json:"operation"`
	URL       string `json:"url,omitempty"`
	Address   string `json:"address,omitempty"`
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

// NewTCPRequest creates a bounded TCP reachability observation. Address must
// be a concrete host:port pair; no URL, credentials, or request payload is
// part of this contract.
func NewTCPRequest(requestID, address string) Request {
	return Request{Protocol: Version, RequestID: requestID, Operation: OperationProbeTCP, Address: address}
}

func (r Request) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported network protocol %q", r.Protocol)
	}
	if strings.TrimSpace(r.RequestID) == "" {
		return fmt.Errorf("network request id is required")
	}
	switch r.Operation {
	case OperationProbe:
		if strings.TrimSpace(r.Address) != "" {
			return fmt.Errorf("HTTP network probe must not include a TCP address")
		}
		parsed, err := url.Parse(strings.TrimSpace(r.URL))
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("network URL must be an absolute HTTP or HTTPS URL")
		}
		if parsed.User != nil {
			return fmt.Errorf("network URL must not contain credentials")
		}
	case OperationProbeTCP:
		if strings.TrimSpace(r.URL) != "" {
			return fmt.Errorf("TCP network probe must not include a URL")
		}
		if err := validateTCPAddress(r.Address); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported network operation %q", r.Operation)
	}
	return nil
}

func validateTCPAddress(value string) error {
	host, rawPort, err := net.SplitHostPort(strings.TrimSpace(value))
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("TCP network address must be a concrete host:port pair")
	}
	if strings.ContainsAny(host, "\x00/\\?#@ \t\r\n") {
		return fmt.Errorf("TCP network address contains an invalid host")
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("TCP network address contains an invalid port")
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
