// Package builder defines the typed observation boundary for Builder
// Packages. The kernel may provide declared candidates; the Builder Package
// owns command lookup and version probing.
package builder

import (
	"fmt"
	"strings"
)

const Version = "xallet.builder.v1"

const OperationObserve = "observe"

// ScopedObservationCapabilityPrefix identifies a Builder Package that owns
// observation for one Builder family. The family suffix is intentionally
// provider-neutral, so multiple Builder Packages can contribute observations
// to one Computer inventory.
const ScopedObservationCapabilityPrefix = "builder.observe."

func ScopedObservationCapability(builderID string) string {
	return ScopedObservationCapabilityPrefix + strings.ToLower(strings.TrimSpace(builderID))
}

type Candidate struct {
	ID           string   `json:"id"`
	PackageID    string   `json:"packageId,omitempty"`
	Name         string   `json:"name,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Commands     []string `json:"commands"`
	VersionArgs  []string `json:"versionArgs,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

func (candidate Candidate) Validate() error {
	if strings.TrimSpace(candidate.ID) == "" {
		return fmt.Errorf("builder candidate id is required")
	}
	if len(candidate.Commands) == 0 {
		return fmt.Errorf("builder candidate %s requires a command", candidate.ID)
	}
	for _, command := range candidate.Commands {
		if strings.TrimSpace(command) == "" {
			return fmt.Errorf("builder candidate %s contains an empty command", candidate.ID)
		}
	}
	for _, argument := range candidate.VersionArgs {
		if strings.TrimSpace(argument) == "" {
			return fmt.Errorf("builder candidate %s contains an empty version argument", candidate.ID)
		}
	}
	return nil
}

type Request struct {
	Protocol   string      `json:"protocol"`
	RequestID  string      `json:"requestId"`
	Operation  string      `json:"operation"`
	Candidates []Candidate `json:"candidates,omitempty"`
}

func NewRequest(requestID string, candidates ...Candidate) Request {
	return Request{
		Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: OperationObserve,
		Candidates: append([]Candidate(nil), candidates...),
	}
}

func (r Request) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported builder protocol %q", r.Protocol)
	}
	if strings.TrimSpace(r.RequestID) == "" {
		return fmt.Errorf("builder request id is required")
	}
	if r.Operation != OperationObserve {
		return fmt.Errorf("unsupported builder operation %q", r.Operation)
	}
	for _, candidate := range r.Candidates {
		if err := candidate.Validate(); err != nil {
			return err
		}
	}
	return nil
}
