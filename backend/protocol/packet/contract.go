// Package packetprotocol defines privacy-safe Packet observations shared by
// Organizer Packages and the Xallet kernel.
package packetprotocol

import (
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.packet.v1"

type Kind string

const (
	KindVolume     Kind = "volume"
	KindNetwork    Kind = "network"
	KindPeripheral Kind = "peripheral"
)

type Request struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
	Kinds     []Kind `json:"kinds,omitempty"`
}

func NewRequest(requestID string, kinds ...Kind) Request {
	return Request{Protocol: Version, RequestID: requestID, Kinds: append([]Kind(nil), kinds...)}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported Packet protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Packet request id is required")
	}
	for _, kind := range request.Kinds {
		if !kind.Valid() {
			return fmt.Errorf("unsupported Packet kind %q", kind)
		}
	}
	return nil
}

type Observation struct {
	ID           string    `json:"id"`
	Kind         Kind      `json:"kind"`
	Name         string    `json:"name,omitempty"`
	Status       string    `json:"status"`
	Capabilities []string  `json:"capabilities,omitempty"`
	ObservedAt   time.Time `json:"observedAt,omitempty"`
}

func (observation Observation) Validate() error {
	if strings.TrimSpace(observation.ID) == "" {
		return fmt.Errorf("Packet observation id is required")
	}
	if !observation.Kind.Valid() {
		return fmt.Errorf("unsupported Packet kind %q", observation.Kind)
	}
	if strings.TrimSpace(observation.Status) == "" {
		return fmt.Errorf("Packet observation status is required")
	}
	for _, capability := range observation.Capabilities {
		if strings.TrimSpace(capability) == "" {
			return fmt.Errorf("Packet observation contains an empty capability")
		}
	}
	return nil
}

func (kind Kind) Valid() bool {
	switch kind {
	case KindVolume, KindNetwork, KindPeripheral:
		return true
	default:
		return false
	}
}

func (request Request) Wants(kind Kind) bool {
	if len(request.Kinds) == 0 {
		return true
	}
	for _, candidate := range request.Kinds {
		if candidate == kind {
			return true
		}
	}
	return false
}
