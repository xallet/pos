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
	ID           string             `json:"id"`
	Kind         Kind               `json:"kind"`
	Name         string             `json:"name,omitempty"`
	Status       string             `json:"status"`
	Capabilities []string           `json:"capabilities,omitempty"`
	Volume       *VolumeSummary     `json:"volume,omitempty"`
	Network      *NetworkSummary    `json:"network,omitempty"`
	Peripheral   *PeripheralSummary `json:"peripheral,omitempty"`
	ObservedAt   time.Time          `json:"observedAt,omitempty"`
}

// VolumeSummary contains capacity facts only. Native mount points, filesystem
// labels, provider handles, and file names never cross the Packet contract.
type VolumeSummary struct {
	Scope          string `json:"scope,omitempty"`
	CapacityBytes  uint64 `json:"capacityBytes,omitempty"`
	AvailableBytes uint64 `json:"availableBytes,omitempty"`
	Writable       bool   `json:"writable,omitempty"`
}

// NetworkSummary describes aggregate connectivity without interface names,
// addresses, MACs, gateways, DNS, SSIDs, or traffic contents.
type NetworkSummary struct {
	Online         bool `json:"online"`
	PrivateNetwork bool `json:"privateNetwork,omitempty"`
	InterfaceCount int  `json:"interfaceCount,omitempty"`
}

// PeripheralSummary identifies a privacy-safe device class and count. It does
// not carry serial numbers, vendor/product IDs, or device names.
type PeripheralSummary struct {
	Class string `json:"class"`
	Count int    `json:"count,omitempty"`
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
	details := 0
	for _, present := range []bool{observation.Volume != nil, observation.Network != nil, observation.Peripheral != nil} {
		if present {
			details++
		}
	}
	if details > 1 {
		return fmt.Errorf("Packet observation contains details for multiple kinds")
	}
	if observation.Volume != nil && observation.Kind != KindVolume {
		return fmt.Errorf("Volume details require a Volume Packet")
	}
	if observation.Network != nil {
		if observation.Kind != KindNetwork {
			return fmt.Errorf("Network details require a Network Packet")
		}
		if observation.Network.InterfaceCount < 0 {
			return fmt.Errorf("Network interface count cannot be negative")
		}
	}
	if observation.Peripheral != nil {
		if observation.Kind != KindPeripheral {
			return fmt.Errorf("Peripheral details require a Peripheral Packet")
		}
		if strings.TrimSpace(observation.Peripheral.Class) == "" || observation.Peripheral.Count < 0 {
			return fmt.Errorf("Peripheral details require a class and non-negative count")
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
