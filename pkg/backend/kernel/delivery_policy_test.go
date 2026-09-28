package kernel

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestApplyDeliveryActionOwnsApprovalAndRetryTransitions(t *testing.T) {
	now := time.Date(2026, time.September, 26, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		status DeliveryStatus
		action DeliveryAction
		want   DeliveryStatus
	}{
		{name: "approve", status: DeliveryPendingApproval, action: DeliveryActionApprove, want: DeliveryQueued},
		{name: "reject", status: DeliveryPendingApproval, action: DeliveryActionReject, want: DeliveryRejected},
		{name: "retry failed", status: DeliveryFailed, action: DeliveryActionRetry, want: DeliveryQueued},
		{name: "retry waiting target", status: DeliveryWaitingTarget, action: DeliveryActionRetry, want: DeliveryQueued},
		{name: "retry scheduled", status: DeliveryRetryWait, action: DeliveryActionRetry, want: DeliveryQueued},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			next := now.Add(time.Hour)
			value, err := ApplyDeliveryAction(Delivery{ID: "delivery-1", Status: testCase.status, LastError: "safe failure", NextAttemptAt: &next}, testCase.action, now)
			if err != nil || value.Status != testCase.want || !value.UpdatedAt.Equal(now) {
				t.Fatalf("transition: value=%+v err=%v", value, err)
			}
			if testCase.action == DeliveryActionApprove && (value.ApprovedAt == nil || !value.ApprovedAt.Equal(now)) {
				t.Fatalf("approval timestamp was not recorded: %+v", value)
			}
			if testCase.action == DeliveryActionReject && (value.RejectedAt == nil || !value.RejectedAt.Equal(now)) {
				t.Fatalf("rejection timestamp was not recorded: %+v", value)
			}
			if testCase.action == DeliveryActionRetry && (value.NextAttemptAt != nil || value.LastError != "") {
				t.Fatalf("manual retry retained prior failure state: %+v", value)
			}
		})
	}
	if _, err := ApplyDeliveryAction(Delivery{ID: "delivery-1", Status: DeliveryDelivered}, DeliveryActionRetry, now); !errors.Is(err, ErrInvalidDeliveryTransition) {
		t.Fatalf("terminal delivery retry error = %v", err)
	}
}

func TestApplyDeliveryExecutionOutcomeOwnsRetryAndTerminalState(t *testing.T) {
	now := time.Date(2026, time.September, 26, 10, 0, 0, 0, time.UTC)
	failed, err := ApplyDeliveryExecutionOutcome(Delivery{ID: "delivery-1", Status: DeliveryDelivering}, DeliveryExecutionOutcome{
		NodeID: "node-1", EndpointID: "endpoint-1", StatusCode: 503,
		Message: "target unavailable", Retryable: true, Now: now,
	})
	if err != nil || failed.Status != DeliveryRetryWait || failed.AttemptCount != 1 || failed.NextAttemptAt == nil || !failed.NextAttemptAt.Equal(now.Add(5*time.Second)) {
		t.Fatalf("first retry outcome: value=%+v err=%v", failed, err)
	}
	last := Delivery{ID: "delivery-1", Status: DeliveryDelivering, AttemptCount: 4}
	last, err = ApplyDeliveryExecutionOutcome(last, DeliveryExecutionOutcome{StatusCode: 503, Message: strings.Repeat("x", 600), Retryable: true, Now: now})
	if err != nil || last.Status != DeliveryFailed || last.AttemptCount != 5 || last.NextAttemptAt != nil || len(last.LastError) != 512 {
		t.Fatalf("bounded terminal outcome: value=%+v err=%v", last, err)
	}
	success, err := ApplyDeliveryExecutionOutcome(Delivery{ID: "delivery-2", Status: DeliveryDelivering}, DeliveryExecutionOutcome{
		Accepted: true, NodeID: "node-1", EndpointID: "endpoint-1", StatusCode: 204, Now: now,
	})
	if err != nil || success.Status != DeliveryDelivered || success.AttemptCount != 1 || success.DeliveredAt == nil || !success.DeliveredAt.Equal(now) || success.LastError != "" {
		t.Fatalf("success outcome: value=%+v err=%v", success, err)
	}
}

func TestDeliveryFailureMessageRemainsBoundedValidUTF8(t *testing.T) {
	now := time.Now().UTC()
	value, err := ApplyDeliveryExecutionOutcome(Delivery{ID: "delivery-utf8", Status: DeliveryDelivering}, DeliveryExecutionOutcome{
		Message: strings.Repeat("é", 300) + string([]byte{0xff}), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(value.LastError) > 512 || !utf8.ValidString(value.LastError) {
		t.Fatalf("delivery message is not bounded valid UTF-8: bytes=%d valid=%t", len(value.LastError), utf8.ValidString(value.LastError))
	}
}

func TestDeliveryDeferralsDoNotCountExternalAttempts(t *testing.T) {
	now := time.Date(2026, time.September, 26, 11, 0, 0, 0, time.UTC)
	value := Delivery{ID: "delivery-1", Status: DeliveryDelivering, AttemptCount: 2}
	deferred, err := DeferDeliveryForLease(value, "lease held", now)
	if err != nil || deferred.Status != DeliveryRetryWait || deferred.AttemptCount != 2 || deferred.NextAttemptAt == nil || !deferred.NextAttemptAt.Equal(now.Add(5*time.Second)) {
		t.Fatalf("lease deferral: value=%+v err=%v", deferred, err)
	}
	waiting, err := MarkDeliveryWaitingTarget(value, "no endpoint", now)
	if err != nil || waiting.Status != DeliveryWaitingTarget || waiting.AttemptCount != 2 || waiting.NextAttemptAt != nil {
		t.Fatalf("target deferral: value=%+v err=%v", waiting, err)
	}
}

func TestSelectDeliveryEndpointAppliesBindingTrustAndRoutePolicy(t *testing.T) {
	now := time.Date(2026, time.September, 26, 12, 0, 0, 0, time.UTC)
	delivery := Delivery{ID: "delivery-1", EntityID: "entity-1", RouteID: "route-1", TargetCapability: "message.receive"}
	route := Route{ID: "route-1", EntityID: "entity-1", AccountLinkID: "account-1", TargetCapability: "message.receive", TargetPlacement: NodePlacementRemote, Enabled: true}
	local := NodeRecord{NodeID: "local", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, TrustLevel: NodeTrustTrusted, LastSeen: now}
	cloud := NodeRecord{NodeID: "cloud", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, TrustLevel: NodeTrustPaired, LastSeen: now.Add(-time.Minute)}
	untrusted := NodeRecord{NodeID: "other", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, TrustLevel: NodeTrustUntrusted, LastSeen: now.Add(time.Minute)}
	request := DeliveryEndpointSelectionRequest{
		Delivery: delivery, Route: route, Nodes: []NodeRecord{local, cloud, untrusted},
		Bindings: []AccountBinding{{EntityID: "entity-1", AccountLinkID: "account-1", NodeID: cloud.NodeID, Status: BindingOnline, Priority: 50, Capabilities: []string{"message.receive"}}},
		Endpoints: []NodeEndpoint{
			{ID: "local-endpoint", NodeID: local.NodeID, Capability: "message.receive", Enabled: true},
			{ID: "cloud-endpoint", NodeID: cloud.NodeID, Capability: "message.receive", Enabled: true},
			{ID: "untrusted-endpoint", NodeID: untrusted.NodeID, Capability: "message.receive", Enabled: true},
		},
	}
	selected, err := SelectDeliveryEndpoint(request)
	if err != nil || selected.Node.NodeID != cloud.NodeID || selected.Endpoint.ID != "cloud-endpoint" {
		t.Fatalf("endpoint selection: selected=%+v err=%v", selected, err)
	}
	request.Route.PreferredNodeID = local.NodeID
	if _, err := SelectDeliveryEndpoint(request); !errors.Is(err, ErrNoEligibleDeliveryEndpoint) {
		t.Fatalf("route placement/preference mismatch error = %v", err)
	}
}

func TestSelectDeliveryEndpointIsDeterministicWithoutBindingScope(t *testing.T) {
	now := time.Date(2026, time.September, 26, 13, 0, 0, 0, time.UTC)
	request := DeliveryEndpointSelectionRequest{
		Delivery: Delivery{ID: "delivery-1", EntityID: "entity-1", RouteID: "route-1", TargetCapability: "receive"},
		Route:    Route{ID: "route-1", EntityID: "entity-1", AccountLinkID: "account-1", TargetCapability: "receive", Enabled: true},
		Nodes: []NodeRecord{
			{NodeID: "paired-newer", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, TrustLevel: NodeTrustPaired, LastSeen: now.Add(time.Hour)},
			{NodeID: "trusted", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, TrustLevel: NodeTrustTrusted, LastSeen: now},
		},
		Endpoints: []NodeEndpoint{
			{ID: "paired", NodeID: "paired-newer", Capability: "receive", Enabled: true},
			{ID: "trusted-b", NodeID: "trusted", Capability: "receive", Enabled: true},
			{ID: "trusted-a", NodeID: "trusted", Capability: "receive", Enabled: true},
		},
	}
	selected, err := SelectDeliveryEndpoint(request)
	if err != nil || selected.Node.NodeID != "trusted" || selected.Endpoint.ID != "trusted-a" {
		t.Fatalf("deterministic trusted endpoint selection: selected=%+v err=%v", selected, err)
	}
}
