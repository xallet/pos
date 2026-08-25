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

type Candidate struct {
	ID           string   `json:"id"`
	PackageID    string   `json:"packageId,omitempty"`
	Name         string   `json:"name,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Commands     []string `json:"commands"`
	VersionArgs  []string `json:"versionArgs,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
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
		if strings.TrimSpace(candidate.ID) == "" || len(candidate.Commands) == 0 {
			return fmt.Errorf("builder candidate id and command are required")
		}
	}
	return nil
}
