package protocol

import (
	"fmt"
	"strings"
	"time"
)

// AuthorizationProtocolVersion is the stable, provider-neutral contract for
// the authorization context attached to Package actions.
const AuthorizationProtocolVersion = "xallet.authorization.v1"

type AuthorizationDecision string

const (
	AuthorizationApproved    AuthorizationDecision = "approved"
	AuthorizationNotRequired AuthorizationDecision = "not_required"
	AuthorizationPending     AuthorizationDecision = "pending"
	AuthorizationDenied      AuthorizationDecision = "denied"
)

// AuthorizationRequest is the identity and intent the kernel evaluates. It
// contains no credentials and can safely cross the Package boundary.
type AuthorizationRequest struct {
	Protocol          string   `json:"protocol"`
	RequestID         string   `json:"requestId"`
	Action            string   `json:"action"`
	Capability        string   `json:"capability"`
	PackageID         string   `json:"packageId"`
	NodeID            string   `json:"nodeId,omitempty"`
	TargetNodeID      string   `json:"targetNodeId,omitempty"`
	WorkerID          string   `json:"workerId,omitempty"`
	BuilderPackageID  string   `json:"builderPackageId,omitempty"`
	ContainerID       string   `json:"containerId,omitempty"`
	PocketID          string   `json:"pocketId,omitempty"`
	ItemID            string   `json:"itemId,omitempty"`
	GrantID           string   `json:"grantId,omitempty"`
	ApprovalID        string   `json:"approvalId,omitempty"`
	CapabilityContext []string `json:"capabilityContext,omitempty"`
}

// AuthorizationDecision is the kernel's decision for one request. A Package
// receives the resulting context, never the policy store or grant database.
type AuthorizationDecisionRecord struct {
	Protocol   string                `json:"protocol"`
	RequestID  string                `json:"requestId"`
	Decision   AuthorizationDecision `json:"decision"`
	GrantID    string                `json:"grantId,omitempty"`
	ApprovalID string                `json:"approvalId,omitempty"`
	Reason     string                `json:"reason,omitempty"`
	ExpiresAt  time.Time             `json:"expiresAt,omitempty"`
}

// AuthorizationContext is the safe authorization result attached to a
// Package request. It is intentionally an attestation of the decision, not a
// replacement for the kernel's durable approval and audit records.
type AuthorizationContext struct {
	Protocol          string                `json:"protocol"`
	RequestID         string                `json:"requestId,omitempty"`
	Decision          AuthorizationDecision `json:"decision"`
	Action            string                `json:"action"`
	Capability        string                `json:"capability"`
	PackageID         string                `json:"packageId"`
	NodeID            string                `json:"nodeId,omitempty"`
	TargetNodeID      string                `json:"targetNodeId,omitempty"`
	WorkerID          string                `json:"workerId,omitempty"`
	BuilderPackageID  string                `json:"builderPackageId,omitempty"`
	ContainerID       string                `json:"containerId,omitempty"`
	PocketID          string                `json:"pocketId,omitempty"`
	ItemID            string                `json:"itemId,omitempty"`
	GrantID           string                `json:"grantId,omitempty"`
	ApprovalID        string                `json:"approvalId,omitempty"`
	CapabilityContext []string              `json:"capabilityContext,omitempty"`
	Reason            string                `json:"reason,omitempty"`
	ExpiresAt         time.Time             `json:"expiresAt,omitempty"`
}

func ValidateAuthorizationRequest(request AuthorizationRequest) error {
	if request.Protocol != AuthorizationProtocolVersion {
		return fmt.Errorf("unsupported authorization protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("authorization request id is required")
	}
	if strings.TrimSpace(request.Action) == "" {
		return fmt.Errorf("authorization action is required")
	}
	if strings.TrimSpace(request.Capability) == "" {
		return fmt.Errorf("authorization capability is required")
	}
	if strings.TrimSpace(request.PackageID) == "" {
		return fmt.Errorf("authorization Package id is required")
	}
	return nil
}

func ValidateAuthorizationDecision(decision AuthorizationDecisionRecord) error {
	if decision.Protocol != AuthorizationProtocolVersion {
		return fmt.Errorf("unsupported authorization protocol %q", decision.Protocol)
	}
	if strings.TrimSpace(decision.RequestID) == "" {
		return fmt.Errorf("authorization decision request id is required")
	}
	switch decision.Decision {
	case AuthorizationApproved, AuthorizationNotRequired, AuthorizationPending, AuthorizationDenied:
		return nil
	default:
		return fmt.Errorf("unsupported authorization decision %q", decision.Decision)
	}
}

func (context AuthorizationContext) Validate() error {
	if context.Protocol != AuthorizationProtocolVersion {
		return fmt.Errorf("unsupported authorization protocol %q", context.Protocol)
	}
	if strings.TrimSpace(context.Action) == "" || strings.TrimSpace(context.Capability) == "" {
		return fmt.Errorf("authorization context requires action and capability")
	}
	if strings.TrimSpace(context.PackageID) == "" {
		return fmt.Errorf("authorization context requires a Package id")
	}
	switch context.Decision {
	case AuthorizationApproved, AuthorizationNotRequired, AuthorizationPending, AuthorizationDenied:
		return nil
	default:
		return fmt.Errorf("unsupported authorization decision %q", context.Decision)
	}
}

func (context AuthorizationContext) AllowsAction() bool {
	return context.Decision == AuthorizationApproved || context.Decision == AuthorizationNotRequired
}

// AllowsCapability reports whether a concrete capability is present in this
// authorization's exact execution scope. It does not imply that the action is
// allowed; callers must check AllowsAction independently.
func (context AuthorizationContext) AllowsCapability(capability string) bool {
	capability = strings.TrimSpace(capability)
	if capability == "" {
		return false
	}
	for _, candidate := range context.CapabilityContext {
		if strings.EqualFold(strings.TrimSpace(candidate), capability) {
			return true
		}
	}
	return false
}
