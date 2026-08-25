package kernel

import (
	"fmt"
	"sort"
	"strings"

	"github.com/akive/xallet/backend/protocol"
)

// ResolutionStatus is the kernel's provider-neutral result for resolving a
// capability request against the current Package/Node graph.
type ResolutionStatus string

const (
	ResolutionResolved    ResolutionStatus = "resolved"
	ResolutionBlocked     ResolutionStatus = "blocked"
	ResolutionUnavailable ResolutionStatus = "unavailable"
)

// ResolutionStepKind identifies one decision or graph object in a resolution
// trail. A trail is deliberately made of safe identities and statuses; it
// never carries executable paths, provider arguments, or credentials.
type ResolutionStepKind string

const (
	ResolutionStepCapability ResolutionStepKind = "capability"
	ResolutionStepPackage    ResolutionStepKind = "package"
	ResolutionStepNode       ResolutionStepKind = "node"
	ResolutionStepManager    ResolutionStepKind = "manager"
	ResolutionStepBuilder    ResolutionStepKind = "builder"
	ResolutionStepContainer  ResolutionStepKind = "container"
	ResolutionStepWorker     ResolutionStepKind = "worker"
)

// CapabilityResolutionRequest is the neutral intent passed to the kernel
// resolver. Package and Node are optional filters, allowing callers to ask for
// either an entity-wide capability or a Computer-local capability.
type CapabilityResolutionRequest struct {
	ID         string `json:"id,omitempty"`
	Capability string `json:"capability"`
	PackageID  string `json:"packageId,omitempty"`
	NodeID     string `json:"nodeId,omitempty"`
}

// ResolutionCandidate is a safe projection of one possible capability
// provider. The runtime builds candidates from observed Packages and graph
// relationships; the kernel chooses among them without knowing providers.
type ResolutionCandidate struct {
	PackageID    string
	PackageRoles []protocol.Role
	NodeID       string
	// Priority is an authority-supplied placement preference. Higher values
	// are selected first; equal priorities remain deterministic by Package and
	// Node identity. A zero value preserves the original identity ordering.
	Priority         int
	ManagerPackageID string
	BuilderPackageID string
	ContainerID      string
	WorkerID         string
	Capabilities     []string
	Status           string
	Health           string
	Trust            string
}

// ResolutionStep records why one candidate or graph object was selected or
// rejected. Outcome is one of requested, selected, observed, rejected, or
// unavailable.
type ResolutionStep struct {
	Kind    ResolutionStepKind `json:"kind"`
	ID      string             `json:"id"`
	Role    protocol.Role      `json:"role,omitempty"`
	Status  string             `json:"status,omitempty"`
	Outcome string             `json:"outcome"`
	Message string             `json:"message"`
}

// ResolutionTrail is the durable, inspectable explanation of a capability
// decision. It is suitable for public projection after the host removes any
// provider-private data.
type ResolutionTrail struct {
	Request           CapabilityResolutionRequest `json:"request"`
	Status            ResolutionStatus            `json:"status"`
	SelectedPackageID string                      `json:"selectedPackageId,omitempty"`
	SelectedNodeID    string                      `json:"selectedNodeId,omitempty"`
	Steps             []ResolutionStep            `json:"steps"`
}

// ResolveCapability deterministically selects the first eligible candidate
// after applying the request filters. Rejected candidates remain in the trail
// so a blocked or surprising choice can be explained without exposing local
// command details.
func ResolveCapability(request CapabilityResolutionRequest, candidates []ResolutionCandidate) (ResolutionTrail, error) {
	request.Capability = strings.TrimSpace(request.Capability)
	request.ID = strings.TrimSpace(request.ID)
	request.PackageID = strings.TrimSpace(request.PackageID)
	request.NodeID = strings.TrimSpace(request.NodeID)
	if request.Capability == "" {
		return ResolutionTrail{}, fmt.Errorf("capability is required for resolution")
	}

	trail := ResolutionTrail{
		Request: request,
		Status:  ResolutionUnavailable,
		Steps: []ResolutionStep{{
			Kind: ResolutionStepCapability, ID: request.Capability,
			Outcome: "requested", Message: "kernel is resolving this capability",
		}},
	}
	ordered := append([]ResolutionCandidate(nil), candidates...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Priority != ordered[j].Priority {
			return ordered[i].Priority > ordered[j].Priority
		}
		if ordered[i].PackageID == ordered[j].PackageID {
			return ordered[i].NodeID < ordered[j].NodeID
		}
		return ordered[i].PackageID < ordered[j].PackageID
	})

	for _, candidate := range ordered {
		if strings.TrimSpace(candidate.PackageID) == "" {
			continue
		}
		if request.PackageID != "" && candidate.PackageID != request.PackageID {
			continue
		}
		if request.NodeID != "" && candidate.NodeID != request.NodeID {
			continue
		}

		if !containsString(candidate.Capabilities, request.Capability) {
			trail.Steps = append(trail.Steps, rejectedCandidateStep(candidate, "Package does not provide the requested capability"))
			continue
		}
		if reason := candidateUnavailableReason(candidate); reason != "" {
			trail.Steps = append(trail.Steps, rejectedCandidateStep(candidate, reason))
			continue
		}

		trail.Status = ResolutionResolved
		trail.SelectedPackageID = candidate.PackageID
		trail.SelectedNodeID = candidate.NodeID
		trail.Steps = append(trail.Steps, selectedCandidateSteps(candidate)...)
		return trail, nil
	}

	if len(trail.Steps) > 1 {
		trail.Status = ResolutionBlocked
		trail.Steps[0].Message = "no eligible Package satisfied the capability request"
	} else {
		trail.Steps[0].Message = "no Package was available to satisfy the capability request"
	}
	return trail, nil
}

func rejectedCandidateStep(candidate ResolutionCandidate, message string) ResolutionStep {
	return ResolutionStep{
		Kind: ResolutionStepPackage, ID: candidate.PackageID, Status: candidate.Status,
		Outcome: "rejected", Message: message,
	}
}

func selectedCandidateSteps(candidate ResolutionCandidate) []ResolutionStep {
	steps := []ResolutionStep{{
		Kind: ResolutionStepPackage, ID: candidate.PackageID, Status: candidate.Status,
		Outcome: "selected", Message: "Package provides the requested capability",
	}}
	if candidate.NodeID != "" {
		steps = append(steps, ResolutionStep{
			Kind: ResolutionStepNode, ID: candidate.NodeID, Outcome: "selected",
			Message: "Computer Node is eligible for this capability",
		})
	}
	if candidate.ManagerPackageID != "" {
		steps = append(steps, ResolutionStep{
			Kind: ResolutionStepManager, ID: candidate.ManagerPackageID,
			Role: protocol.RoleManager, Outcome: "observed",
			Message: "Manager Package supplies the execution boundary",
		})
	}
	if candidate.BuilderPackageID != "" {
		steps = append(steps, ResolutionStep{
			Kind: ResolutionStepBuilder, ID: candidate.BuilderPackageID,
			Role: protocol.RoleBuilder, Outcome: "observed",
			Message: "Builder Package supplies the execution engine",
		})
	}
	if candidate.ContainerID != "" {
		steps = append(steps, ResolutionStep{
			Kind: ResolutionStepContainer, ID: candidate.ContainerID,
			Outcome: "observed", Message: "Manager-created Container contains the work",
		})
	}
	if candidate.WorkerID != "" {
		steps = append(steps, ResolutionStep{
			Kind: ResolutionStepWorker, ID: candidate.WorkerID,
			Outcome: "observed", Message: "Worker instance performs the active work",
		})
	}
	return steps
}

func candidateUnavailableReason(candidate ResolutionCandidate) string {
	status := strings.ToLower(strings.TrimSpace(candidate.Status))
	if status == "blocked" || status == "failed" || status == "unavailable" || status == "disabled" {
		return "Package status is " + status
	}
	health := strings.ToLower(strings.TrimSpace(candidate.Health))
	if health == "failed" || health == "unhealthy" {
		return "Package health is " + health
	}
	if strings.EqualFold(strings.TrimSpace(candidate.Trust), "untrusted") {
		return "Package is untrusted"
	}
	return ""
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == wanted {
			return true
		}
	}
	return false
}
