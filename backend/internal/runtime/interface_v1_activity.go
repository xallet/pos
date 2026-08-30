package runtime

import (
	"errors"
	"sort"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Activity projects runtime audit and operation records into the public
// activity model. The HTTP Package owns endpoint dispatch and envelopes;
// runtime owns only the policy-specific projection from durable records.
func (f serverInterfaceFacade) V1Activity() ([]httpinterface.V1Activity, error) {
	control, ok := f.server.routing()
	if !ok {
		return nil, errors.New("xallet control plane is unavailable")
	}
	audit, err := control.ListAudit()
	if err != nil {
		return nil, err
	}
	operations := []Operation{}
	if _, entityErr := control.GetEntity(); entityErr == nil {
		operations, err = control.ListOperations(100)
		if err != nil {
			return nil, err
		}
	} else if !errors.Is(entityErr, ErrControlPlaneNotConfigured) {
		return nil, entityErr
	}
	values := make([]httpinterface.V1Activity, 0, len(audit)+len(operations))
	for _, entry := range audit {
		values = append(values, v1ActivityFromAudit(entry))
	}
	for _, operation := range operations {
		values = append(values, v1ActivityFromOperation(operation))
	}
	sort.Slice(values, func(i, j int) bool { return values[i].OccurredAt.After(values[j].OccurredAt) })
	return values, nil
}

func v1ActivityFromAudit(entry AuditEntry) httpinterface.V1Activity {
	value := httpinterface.V1Activity{ID: "audit:" + entry.ID, Kind: "system.activity", Title: "Xallet recorded activity", Summary: "A change was recorded safely in this Xallet.", Subject: entry.ResourceID, OccurredAt: entry.OccurredAt}
	switch entry.Kind {
	case "PROFILE_ESTABLISHED":
		value.Kind, value.Title, value.Summary, value.Action = "entity.established", "Your Xallet was created", "Your Profile and owner Identity are ready.", "view_entity"
	case "HOST_RUNTIME_INVENTORY_UPDATED":
		value.Kind, value.Title, value.Summary, value.Action = "computer.updated", "This Computer was checked", "Xallet refreshed the capabilities available on this Computer.", "view_computer"
	case "COMPUTER_REGISTRATION_DEFERRED":
		value.Kind, value.Title, value.Summary, value.Action = "computer.needs_attention", "This Computer still needs checking", "Xallet will retry its local capability check shortly.", "refresh_computer"
	case "COMPUTER_HEALTH_CHANGED":
		value.Kind, value.Title, value.Summary, value.Action = "computer.health_changed", "Computer health changed", "One or more capabilities may need attention.", "view_computer"
	case "HOST_CAPABILITY_ALLOWED":
		value.Kind, value.Title, value.Summary, value.Action = "worker.capability_allowed", "Xallet allowed protected work", "An approved Worker received the Host capability it needed.", "view_load"
	case "HOST_CAPABILITY_DENIED":
		value.Kind, value.Title, value.Summary, value.Action = "worker.capability_denied", "Xallet blocked protected work", "A Worker was stopped before using a Host capability.", "view_load"
	}
	return value
}

func v1ActivityFromOperation(operation Operation) httpinterface.V1Activity {
	value := httpinterface.V1Activity{ID: "operation:" + operation.ID, Kind: "operation.updated", Title: "Xallet updated a request", Summary: "A requested action changed state.", Subject: operation.Subject, OccurredAt: operation.UpdatedAt}
	switch operation.Status {
	case OperationCompleted:
		value.Kind, value.Title, value.Summary = "operation.completed", "Requested action completed", "Xallet completed the requested action."
	case OperationBlocked, OperationRequiresApproval:
		value.Kind, value.Title, value.Summary, value.Action = "operation.needs_attention", "Requested action needs attention", "Xallet needs a decision or a missing requirement before it can continue.", "view_operation"
	case OperationFailed:
		value.Kind, value.Title, value.Summary, value.Action = "operation.failed", "Requested action could not finish", "Review the action to decide what to do next.", "view_operation"
	case OperationRunning, OperationAccepted:
		value.Kind, value.Title, value.Summary = "operation.running", "Requested action is in progress", "Xallet is working on the requested action."
	}
	return value
}
