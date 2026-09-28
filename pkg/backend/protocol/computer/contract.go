// Package computer defines the provider-neutral contract for observing the
// execution environment of a Computer. It carries placement-safe facts only;
// host names, addresses, interface names, and credentials stay in the
// Organizer Package.
package computer

import (
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.computer.v1"

type Request struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
}

type Network struct {
	InterfaceCount int  `json:"interfaceCount,omitempty"`
	Online         bool `json:"online"`
	PrivateNetwork bool `json:"privateNetwork"`
}

type Response struct {
	Protocol            string    `json:"protocol"`
	RequestID           string    `json:"requestId"`
	OK                  bool      `json:"ok"`
	Error               string    `json:"error,omitempty"`
	Schema              string    `json:"schema"`
	Platform            string    `json:"platform"`
	Architecture        string    `json:"architecture"`
	Runtime             string    `json:"runtime"`
	CPUCount            int       `json:"cpuCount,omitempty"`
	CPUCapacity         float64   `json:"cpuCapacity,omitempty"`
	MemoryCapacityBytes uint64    `json:"memoryCapacityBytes,omitempty"`
	Containerized       bool      `json:"containerized,omitempty"`
	Network             Network   `json:"network"`
	ObservedAt          time.Time `json:"observedAt"`
}

func NewRequest(requestID string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID)}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported computer protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("computer request id is required")
	}
	return nil
}
