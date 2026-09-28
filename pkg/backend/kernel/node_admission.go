package kernel

import (
	"errors"
	"strings"
)

type NodeAdmissionClass string
type NodeTrustRequirement string

const (
	NodeAdmissionAny           NodeAdmissionClass = "any"
	NodeAdmissionRuntime       NodeAdmissionClass = "runtime"
	NodeAdmissionMain          NodeAdmissionClass = "main"
	NodeAdmissionSynchronizing NodeAdmissionClass = "synchronizing"
	NodeAdmissionLink          NodeAdmissionClass = "link"

	NodeTrustAny        NodeTrustRequirement = "any"
	NodeTrustPairedOnly NodeTrustRequirement = "paired"
	NodeTrustControl    NodeTrustRequirement = "control"
	NodeTrustFull       NodeTrustRequirement = "full"
)

var (
	ErrNodeEntityMismatch    = errors.New("Node does not belong to the Entity")
	ErrNodeClassMismatch     = errors.New("Node has the wrong peer class")
	ErrNodeTrustInsufficient = errors.New("Node trust is insufficient")
)

type NodeAdmissionRequest struct {
	EntityID string
	Class    NodeAdmissionClass
	Trust    NodeTrustRequirement
}

// AdmitNode is the neutral Node membership, peer-class, and trust gate used by
// runtime adapters before signature verification or host effects. Cryptographic
// verification remains outside this pure record decision.
func AdmitNode(node NodeRecord, request NodeAdmissionRequest) error {
	request.EntityID = strings.TrimSpace(request.EntityID)
	if request.EntityID != "" && node.EntityID != request.EntityID {
		return ErrNodeEntityMismatch
	}
	class := request.Class
	if class == "" {
		class = NodeAdmissionAny
	}
	switch class {
	case NodeAdmissionAny:
	case NodeAdmissionRuntime:
		if node.NodeKind != NodeKindHost && node.NodeKind != NodeKindGuest {
			return ErrNodeClassMismatch
		}
	case NodeAdmissionMain:
		if node.NodeKind != NodeKindHost || node.PeerRole != PeerRoleMain {
			return ErrNodeClassMismatch
		}
	case NodeAdmissionSynchronizing:
		if node.PeerRole != PeerRoleMain && node.PeerRole != PeerRoleSync {
			return ErrNodeClassMismatch
		}
	case NodeAdmissionLink:
		if node.PeerRole != PeerRoleLink {
			return ErrNodeClassMismatch
		}
	default:
		return errors.New("Node admission class is invalid")
	}
	trust := request.Trust
	if trust == "" {
		trust = NodeTrustAny
	}
	switch trust {
	case NodeTrustAny:
	case NodeTrustPairedOnly:
		if node.TrustLevel != NodeTrustPaired {
			return ErrNodeTrustInsufficient
		}
	case NodeTrustControl:
		if node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted {
			return ErrNodeTrustInsufficient
		}
	case NodeTrustFull:
		if node.TrustLevel != NodeTrustTrusted {
			return ErrNodeTrustInsufficient
		}
	default:
		return errors.New("Node trust requirement is invalid")
	}
	return nil
}

func NodeAdmitted(node NodeRecord, request NodeAdmissionRequest) bool {
	return AdmitNode(node, request) == nil
}

func ValidNodeTrustLevel(value NodeTrustLevel) bool {
	switch value {
	case NodeTrustUntrusted, NodeTrustPaired, NodeTrustTrusted:
		return true
	default:
		return false
	}
}
