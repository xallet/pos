package kernel

import (
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type DeliveryAction string

const (
	DeliveryActionApprove DeliveryAction = "approve"
	DeliveryActionReject  DeliveryAction = "reject"
	DeliveryActionRetry   DeliveryAction = "retry"
)

var (
	ErrInvalidDeliveryTransition  = errors.New("invalid delivery transition")
	ErrNoEligibleDeliveryEndpoint = errors.New("no eligible node endpoint")
)

// ApplyDeliveryAction owns user-driven approval and retry transitions. The
// caller persists the returned record and emits control/audit effects only
// after this policy succeeds.
func ApplyDeliveryAction(value Delivery, action DeliveryAction, now time.Time) (Delivery, error) {
	if value.ID == "" || now.IsZero() {
		return value, ErrInvalidDeliveryTransition
	}
	now = now.UTC()
	switch action {
	case DeliveryActionApprove:
		if value.Status != DeliveryPendingApproval {
			return value, ErrInvalidDeliveryTransition
		}
		value.Status = DeliveryQueued
		value.ApprovedAt = &now
		value.NextAttemptAt = nil
	case DeliveryActionReject:
		if value.Status != DeliveryPendingApproval {
			return value, ErrInvalidDeliveryTransition
		}
		value.Status = DeliveryRejected
		value.RejectedAt = &now
		value.NextAttemptAt = nil
	case DeliveryActionRetry:
		if value.Status != DeliveryFailed && value.Status != DeliveryWaitingTarget && value.Status != DeliveryRetryWait {
			return value, ErrInvalidDeliveryTransition
		}
		value.Status = DeliveryQueued
		value.NextAttemptAt = nil
		value.LastError = ""
	default:
		return value, ErrInvalidDeliveryTransition
	}
	value.UpdatedAt = now
	return value, nil
}

// DeliveryExecutionOutcome is the neutral result of one selected delivery
// Worker attempt. Provider response bodies and diagnostics are not part of the
// decision; Message must already be the runtime's bounded safe summary.
type DeliveryExecutionOutcome struct {
	Accepted   bool
	NodeID     string
	EndpointID string
	StatusCode int
	Message    string
	Retryable  bool
	Now        time.Time
}

// ApplyDeliveryExecutionOutcome owns terminal success, bounded retries, and
// failure transitions after a claimed delivery attempt.
func ApplyDeliveryExecutionOutcome(value Delivery, outcome DeliveryExecutionOutcome) (Delivery, error) {
	if value.ID == "" || value.Status != DeliveryDelivering || outcome.Now.IsZero() {
		return value, ErrInvalidDeliveryTransition
	}
	now := outcome.Now.UTC()
	value.SelectedNodeID = strings.TrimSpace(outcome.NodeID)
	value.EndpointID = strings.TrimSpace(outcome.EndpointID)
	value.AttemptCount++
	value.LastStatusCode = outcome.StatusCode
	value.UpdatedAt = now
	value.NextAttemptAt = nil
	if outcome.Accepted {
		value.Status = DeliveryDelivered
		value.LastError = ""
		value.DeliveredAt = &now
		return value, nil
	}
	value.Status = DeliveryFailed
	value.LastError = boundedDeliveryMessage(outcome.Message)
	if outcome.Retryable && value.AttemptCount < maxDeliveryAttempts {
		delay := deliveryRetryDelays[value.AttemptCount-1]
		next := now.Add(delay)
		value.Status = DeliveryRetryWait
		value.NextAttemptAt = &next
	}
	return value, nil
}

const maxDeliveryAttempts = 5

var deliveryRetryDelays = [...]time.Duration{
	5 * time.Second,
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
}

// DeferDeliveryForLease returns a claimed delivery to the short retry queue
// without counting an external attempt.
func DeferDeliveryForLease(value Delivery, message string, now time.Time) (Delivery, error) {
	if value.ID == "" || value.Status != DeliveryDelivering || now.IsZero() {
		return value, ErrInvalidDeliveryTransition
	}
	now = now.UTC()
	next := now.Add(deliveryRetryDelays[0])
	value.Status = DeliveryRetryWait
	value.NextAttemptAt = &next
	value.LastError = boundedDeliveryMessage(message)
	value.UpdatedAt = now
	return value, nil
}

// MarkDeliveryWaitingTarget blocks a claimed delivery until routing state is
// changed or an operator explicitly retries it. Endpoint discovery itself
// remains a host-store lookup around the pure selector below.
func MarkDeliveryWaitingTarget(value Delivery, message string, now time.Time) (Delivery, error) {
	if value.ID == "" || value.Status != DeliveryDelivering || now.IsZero() {
		return value, ErrInvalidDeliveryTransition
	}
	value.Status = DeliveryWaitingTarget
	value.NextAttemptAt = nil
	value.LastError = boundedDeliveryMessage(message)
	value.UpdatedAt = now.UTC()
	return value, nil
}

func boundedDeliveryMessage(message string) string {
	message = strings.TrimSpace(strings.ToValidUTF8(message, ""))
	if len(message) > 512 {
		end := 512
		for end > 0 && !utf8.RuneStart(message[end]) {
			end--
		}
		message = message[:end]
	}
	return message
}

type DeliveryEndpointSelectionRequest struct {
	Delivery  Delivery
	Route     Route
	Nodes     []NodeRecord
	Bindings  []AccountBinding
	Endpoints []NodeEndpoint
}

type DeliveryEndpointSelection struct {
	Endpoint NodeEndpoint
	Node     NodeRecord
}

// SelectDeliveryEndpoint applies Entity trust, route placement, preferred
// Node, account-binding capability, health recency, and deterministic identity
// ordering to host-projected endpoint records.
func SelectDeliveryEndpoint(request DeliveryEndpointSelectionRequest) (DeliveryEndpointSelection, error) {
	delivery, route := request.Delivery, request.Route
	if delivery.ID == "" || delivery.EntityID == "" || delivery.RouteID == "" || delivery.TargetCapability == "" ||
		route.ID != delivery.RouteID || route.EntityID != delivery.EntityID || route.AccountLinkID == "" ||
		route.TargetCapability != delivery.TargetCapability || !route.Enabled {
		return DeliveryEndpointSelection{}, ErrNoEligibleDeliveryEndpoint
	}
	bindingPriority := make(map[string]int)
	bindingScoped := false
	for _, binding := range request.Bindings {
		if binding.EntityID != delivery.EntityID || binding.AccountLinkID != route.AccountLinkID ||
			(binding.Status != BindingOnline && binding.Status != BindingDegraded) ||
			!containsString(binding.Capabilities, delivery.TargetCapability) {
			continue
		}
		bindingScoped = true
		if current, found := bindingPriority[binding.NodeID]; !found || binding.Priority > current {
			bindingPriority[binding.NodeID] = binding.Priority
		}
	}
	nodes := make(map[string]NodeRecord, len(request.Nodes))
	for _, node := range request.Nodes {
		if AdmitNode(node, NodeAdmissionRequest{EntityID: delivery.EntityID, Class: NodeAdmissionAny, Trust: NodeTrustControl}) != nil {
			continue
		}
		if route.PreferredNodeID != "" && node.NodeID != route.PreferredNodeID {
			continue
		}
		if route.TargetPlacement != "" && node.Placement != route.TargetPlacement {
			continue
		}
		if bindingScoped {
			if _, found := bindingPriority[node.NodeID]; !found {
				continue
			}
		}
		nodes[node.NodeID] = node
	}
	type candidate struct {
		endpoint NodeEndpoint
		node     NodeRecord
		priority int
	}
	candidates := make([]candidate, 0, len(request.Endpoints))
	for _, endpoint := range request.Endpoints {
		node, found := nodes[endpoint.NodeID]
		if !found || !endpoint.Enabled || endpoint.Capability != delivery.TargetCapability {
			continue
		}
		candidates = append(candidates, candidate{endpoint: endpoint, node: node, priority: bindingPriority[node.NodeID]})
	}
	if len(candidates) == 0 {
		return DeliveryEndpointSelection{}, ErrNoEligibleDeliveryEndpoint
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if left.priority != right.priority {
			return left.priority > right.priority
		}
		if left.node.TrustLevel != right.node.TrustLevel {
			return left.node.TrustLevel == NodeTrustTrusted
		}
		if !left.node.LastSeen.Equal(right.node.LastSeen) {
			return left.node.LastSeen.After(right.node.LastSeen)
		}
		if left.node.NodeID != right.node.NodeID {
			return left.node.NodeID < right.node.NodeID
		}
		return left.endpoint.ID < right.endpoint.ID
	})
	return DeliveryEndpointSelection{Endpoint: candidates[0].endpoint, Node: candidates[0].node}, nil
}
