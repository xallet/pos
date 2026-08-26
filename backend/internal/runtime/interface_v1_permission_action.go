package runtime

import (
	"errors"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1PermissionAction starts the asynchronous permission decision owned by the
// runtime control plane and returns only its public operation projection.
func (f serverInterfaceFacade) V1PermissionAction(id string, input httpinterface.V1ActionInput) (httpinterface.V1Operation, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Operation{}, errors.New("xallet control plane is unavailable")
	}
	if input.Action != "approve" && input.Action != "reject" {
		return httpinterface.V1Operation{}, errors.New("permission actions are approve or reject")
	}
	approvalID := strings.TrimPrefix(id, "approval:")
	op, err := control.CreateOperation("permission."+input.Action, "permission:"+id)
	if err != nil {
		return httpinterface.V1Operation{}, err
	}
	go func() {
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "recording permission decision", nil)
		value, decideErr := control.DecidePocketApproval(approvalID, input.Action == "approve")
		if decideErr != nil {
			_, _ = control.UpdateOperation(op.ID, OperationFailed, decideErr.Error(), nil)
			return
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "permission decision recorded", map[string]any{"permission": v1PermissionFromApproval(value)})
	}()
	return v1OperationFromRuntime(op), nil
}
