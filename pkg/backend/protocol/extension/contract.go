// Package extension defines versioned platform-contribution contracts.
//
// Extensions contribute behavior to xalletd itself. They are distinct from
// observed Computer Packages and their Organizer, Manager, Builder, or Worker
// roles. A descriptor requests no authority: the host admits an implementation
// and checks its scoped access for every call.
package extension

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.extension.v1"

type Point string

const (
	PointAPIInterface Point = "api-interface"
	PointPolicy       Point = "policy"
	PointEvent        Point = "event"
	PointStorage      Point = "storage"
	PointTransport    Point = "transport"
	PointScheduling   Point = "scheduling"
)

type Mode string

const (
	ModeCompiledIn       Mode = "compiled-in"
	ModeProcessStdio     Mode = "process-stdio"
	ModeProcessIPC       Mode = "process-ipc"
	ModeAuthenticatedRPC Mode = "authenticated-rpc"
	ModeNativeLibrary    Mode = "native-library"
	ModeGoPlugin         Mode = "go-plugin"
)

// Descriptor describes an implementation before it is loaded. Artifact
// digests, operator trust, and grants are verified by the host; none are
// created by this value.
type Descriptor struct {
	Protocol      string         `json:"protocol"`
	ID            string         `json:"id"`
	Version       string         `json:"version"`
	Contributions []Contribution `json:"contributions"`
	Modes         []Mode         `json:"modes"`
	Platforms     []string       `json:"platforms,omitempty"`
	Artifact      Artifact       `json:"artifact,omitempty"`
}

type Artifact struct {
	Digest string `json:"digest,omitempty"`
}

type Contribution struct {
	ID                      string   `json:"id"`
	Point                   Point    `json:"point"`
	ContractVersion         string   `json:"contractVersion"`
	HostOperations          []string `json:"hostOperations,omitempty"`
	ExclusiveHostOperations []string `json:"exclusiveHostOperations,omitempty"`
}

// Selection is host configuration. The selected mode is explicit: there is
// never a silent fallback from a failed native, Go, RPC, or process binding.
type Selection struct {
	ImplementationID string          `json:"implementationId"`
	ContributionID   string          `json:"contributionId"`
	ContractVersion  string          `json:"contractVersion"`
	Mode             Mode            `json:"mode"`
	Required         bool            `json:"required"`
	Config           json.RawMessage `json:"config,omitempty"`
}

// Invocation is the portable host-call envelope. Caller, targets,
// generation, and state revision are supplied by the host and must never be
// trusted when asserted by an extension response.
type Invocation struct {
	Protocol       string          `json:"protocol"`
	InstanceID     string          `json:"instanceId"`
	Generation     uint64          `json:"generation"`
	ContributionID string          `json:"contributionId"`
	RequestID      string          `json:"requestId"`
	CallerID       string          `json:"callerId,omitempty"`
	TargetIDs      []string        `json:"targetIds,omitempty"`
	StateRevision  uint64          `json:"stateRevision,omitempty"`
	Operation      string          `json:"operation"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	Deadline       time.Time       `json:"deadline,omitempty"`
}

func (d Descriptor) Validate() error {
	if d.Protocol != Version || !identifier(d.ID) || !identifier(d.Version) || len(d.Contributions) == 0 || len(d.Modes) == 0 {
		return fmt.Errorf("invalid extension descriptor")
	}
	seenModes := map[Mode]bool{}
	for _, mode := range d.Modes {
		if !validMode(mode) || seenModes[mode] {
			return fmt.Errorf("invalid or duplicate extension mode %q", mode)
		}
		seenModes[mode] = true
	}
	seen := map[string]bool{}
	for _, contribution := range d.Contributions {
		if !identifier(contribution.ID) || !validPoint(contribution.Point) || contribution.ContractVersion != Version || seen[contribution.ID] {
			return fmt.Errorf("invalid or duplicate extension contribution %q", contribution.ID)
		}
		seen[contribution.ID] = true
		operations := map[string]bool{}
		for _, operation := range contribution.HostOperations {
			if !identifier(operation) || operations[operation] {
				return fmt.Errorf("invalid or duplicate host operation %q", operation)
			}
			operations[operation] = true
		}
		exclusive := map[string]bool{}
		for _, operation := range contribution.ExclusiveHostOperations {
			if !identifier(operation) || !operations[operation] || exclusive[operation] {
				return fmt.Errorf("invalid or duplicate exclusive host operation %q", operation)
			}
			exclusive[operation] = true
		}
	}
	return nil
}

func (s Selection) ValidateAgainst(d Descriptor) error {
	if err := d.Validate(); err != nil {
		return err
	}
	contribution, found := d.Contribution(s.ContributionID)
	if s.ImplementationID != d.ID || !identifier(s.ContributionID) || !found || s.ContractVersion != contribution.ContractVersion || !validMode(s.Mode) || !containsMode(d.Modes, s.Mode) {
		return fmt.Errorf("extension selection does not match admitted descriptor")
	}
	if len(s.Config) > 0 && !json.Valid(s.Config) {
		return fmt.Errorf("extension selection config must be JSON")
	}
	return nil
}

func (i Invocation) Validate() error {
	if i.Protocol != Version || !identifier(i.InstanceID) || i.Generation == 0 || !identifier(i.ContributionID) || !identifier(i.RequestID) || !identifier(i.Operation) || len(i.Payload) > 8<<20 || (len(i.Payload) > 0 && !json.Valid(i.Payload)) {
		return fmt.Errorf("invalid extension invocation")
	}
	for _, target := range i.TargetIDs {
		if !identifier(target) {
			return fmt.Errorf("invalid extension target")
		}
	}
	return nil
}

// Contribution returns the declared contribution with the supplied stable ID.
// It lets the host validate selection-specific contract and exclusivity rules
// without inventing contribution semantics from implementation identity.
func (d Descriptor) Contribution(id string) (Contribution, bool) {
	for _, v := range d.Contributions {
		if v.ID == id {
			return v, true
		}
	}
	return Contribution{}, false
}
func containsMode(values []Mode, wanted Mode) bool {
	for _, v := range values {
		if v == wanted {
			return true
		}
	}
	return false
}
func identifier(value string) bool {
	value = strings.TrimSpace(value)
	// Registry identities use stable reverse-domain paths such as
	// xallet.io/api-v1. They are protocol identifiers, never filesystem paths;
	// backslashes, whitespace, traversal, and empty segments stay forbidden.
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, " \t\r\n\\") && !strings.Contains(value, "//") && !strings.HasPrefix(value, "/") && !strings.HasSuffix(value, "/") && !strings.Contains(value, "../")
}
func validPoint(value Point) bool {
	switch value {
	case PointAPIInterface, PointPolicy, PointEvent, PointStorage, PointTransport, PointScheduling:
		return true
	}
	return false
}
func validMode(value Mode) bool {
	switch value {
	case ModeCompiledIn, ModeProcessStdio, ModeProcessIPC, ModeAuthenticatedRPC, ModeNativeLibrary, ModeGoPlugin:
		return true
	}
	return false
}
