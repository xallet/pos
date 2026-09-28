package kernel

import (
	"errors"
	"strings"
	"time"
)

// PackageTrustLevel is the host's verified trust classification for a Package
// descriptor. It is separate from Node trust and from an observation Grant.
type PackageTrustLevel string

const (
	PackageTrustLocal     PackageTrustLevel = "local"
	PackageTrustTrusted   PackageTrustLevel = "trusted"
	PackageTrustUntrusted PackageTrustLevel = "untrusted"
)

type ObservationAdmissionRequest struct {
	CompositionConfigured bool
	PackageSelected       bool
	PackageTrust          PackageTrustLevel
	EntityID              string
	PackageID             string
	NodeID                string
	Grant                 *ObservationGrant
}

// ObservationAdmission distinguishes privacy-safe Package/Packet summaries
// from detailed Worker/Container/installation records and from observations
// that must remain outside the trusted Computer graph.
type ObservationAdmission struct {
	Detailed bool
	External bool
}

// BuildObservationGrant validates and normalizes the durable owner decision.
// The host validates an optional Node scope against Entity membership first.
func BuildObservationGrant(input ObservationGrantInput, entityID, id string, existing *ObservationGrant, now time.Time) (ObservationGrant, error) {
	entityID = strings.TrimSpace(entityID)
	input.ID = strings.TrimSpace(firstNonEmpty(input.ID, id))
	input.PackageID = strings.TrimSpace(input.PackageID)
	input.NodeID = strings.TrimSpace(input.NodeID)
	if entityID == "" {
		return ObservationGrant{}, errors.New("observation grant requires an Entity")
	}
	if input.ID == "" {
		return ObservationGrant{}, errors.New("observation grant id is required")
	}
	if input.PackageID == "" {
		return ObservationGrant{}, errors.New("packageId is required")
	}
	createdAt := now
	if existing != nil {
		if existing.EntityID != entityID {
			return ObservationGrant{}, errors.New("observation grant belongs to another Entity")
		}
		createdAt = existing.CreatedAt
	}
	allowDetails, enabled := true, true
	if input.AllowDetails != nil {
		allowDetails = *input.AllowDetails
	}
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	return ObservationGrant{
		ID: input.ID, EntityID: entityID, PackageID: input.PackageID, NodeID: input.NodeID,
		AllowDetails: allowDetails, Enabled: enabled, CreatedAt: createdAt, UpdatedAt: now,
	}, nil
}

// DecideObservationAdmission applies composition, Package trust, Entity
// ownership, and durable Grant policy without accessing registry or storage.
func DecideObservationAdmission(request ObservationAdmissionRequest) (ObservationAdmission, error) {
	request.EntityID = strings.TrimSpace(request.EntityID)
	request.PackageID = strings.TrimSpace(request.PackageID)
	request.NodeID = strings.TrimSpace(request.NodeID)
	request.PackageTrust = PackageTrustLevel(strings.ToLower(strings.TrimSpace(string(request.PackageTrust))))
	if request.PackageID == "" {
		return ObservationAdmission{}, errors.New("observation Package id is required")
	}
	if !request.PackageSelected {
		if request.CompositionConfigured {
			return ObservationAdmission{External: true}, nil
		}
		return ObservationAdmission{Detailed: true}, nil
	}
	switch request.PackageTrust {
	case PackageTrustUntrusted:
		return ObservationAdmission{External: true}, nil
	case PackageTrustLocal:
		return ObservationAdmission{Detailed: true}, nil
	case PackageTrustTrusted:
		if request.EntityID == "" {
			return ObservationAdmission{Detailed: true}, nil
		}
		grant := request.Grant
		detailed := grant != nil && grant.Enabled && grant.AllowDetails &&
			grant.EntityID == request.EntityID && grant.PackageID == request.PackageID &&
			(grant.NodeID == "" || grant.NodeID == request.NodeID)
		return ObservationAdmission{Detailed: detailed}, nil
	default:
		return ObservationAdmission{}, errors.New("observation Package trust level is invalid")
	}
}
