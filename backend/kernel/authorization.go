package kernel

import (
	"fmt"
	"strings"

	"github.com/akive/xallet/backend/protocol"
)

// BuildAuthorizationContext binds a kernel decision to the exact Package
// action it authorizes. The binding prevents a Package from reusing an
// approval for a different action, Package, or request identity.
func BuildAuthorizationContext(request protocol.AuthorizationRequest, decision protocol.AuthorizationDecisionRecord) (protocol.AuthorizationContext, error) {
	if err := protocol.ValidateAuthorizationRequest(request); err != nil {
		return protocol.AuthorizationContext{}, err
	}
	if err := protocol.ValidateAuthorizationDecision(decision); err != nil {
		return protocol.AuthorizationContext{}, err
	}
	if decision.RequestID != request.RequestID {
		return protocol.AuthorizationContext{}, fmt.Errorf("authorization decision does not match request")
	}
	if decision.ApprovalID != "" && request.ApprovalID != "" && decision.ApprovalID != request.ApprovalID {
		return protocol.AuthorizationContext{}, fmt.Errorf("authorization approval does not match request")
	}
	if decision.GrantID != "" && request.GrantID != "" && decision.GrantID != request.GrantID {
		return protocol.AuthorizationContext{}, fmt.Errorf("authorization grant does not match request")
	}
	approvalID := firstNonEmpty(decision.ApprovalID, request.ApprovalID)
	grantID := firstNonEmpty(decision.GrantID, request.GrantID)
	value := protocol.AuthorizationContext{
		Protocol:          protocol.AuthorizationProtocolVersion,
		RequestID:         request.RequestID,
		Decision:          decision.Decision,
		Action:            request.Action,
		Capability:        request.Capability,
		PackageID:         request.PackageID,
		NodeID:            request.NodeID,
		TargetNodeID:      request.TargetNodeID,
		WorkerID:          request.WorkerID,
		BuilderPackageID:  request.BuilderPackageID,
		ContainerID:       request.ContainerID,
		PocketID:          request.PocketID,
		ItemID:            request.ItemID,
		GrantID:           grantID,
		ApprovalID:        approvalID,
		CapabilityContext: append([]string(nil), request.CapabilityContext...),
		Reason:            strings.TrimSpace(decision.Reason),
		ExpiresAt:         decision.ExpiresAt,
	}
	if err := value.Validate(); err != nil {
		return protocol.AuthorizationContext{}, err
	}
	return value, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
