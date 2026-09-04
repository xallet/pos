package runtime

import (
	"errors"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1PermissionAction starts an asynchronous permission decision or standing
// policy lifecycle change and returns only its public operation projection.
func (f serverInterfaceFacade) V1PermissionAction(id string, input httpinterface.V1ActionInput) (httpinterface.V1Operation, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Operation{}, errors.New("xallet control plane is unavailable")
	}
	id = strings.TrimSpace(id)
	input.Action = strings.TrimSpace(input.Action)
	switch input.Action {
	case "approve", "reject":
		if !strings.HasPrefix(id, "approval:") || strings.TrimPrefix(id, "approval:") == "" {
			return httpinterface.V1Operation{}, errors.New("approve and reject require a pending permission request")
		}
	case "enable", "disable", "revoke":
		if (!strings.HasPrefix(id, "grant:") && !strings.HasPrefix(id, "pocket-grant:")) || strings.HasSuffix(id, ":") {
			return httpinterface.V1Operation{}, errors.New("enable, disable, and revoke require a standing permission")
		}
	default:
		return httpinterface.V1Operation{}, errors.New("permission action must be approve, reject, enable, disable, or revoke")
	}
	if _, err := f.server.v1Permission(control, id); err != nil {
		return httpinterface.V1Operation{}, err
	}
	op, err := control.CreateOperation("permission."+input.Action, "permission:"+id)
	if err != nil {
		return httpinterface.V1Operation{}, err
	}
	go func() {
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "updating permission", nil)
		value, actionErr := applyV1PermissionAction(control, id, input.Action)
		if actionErr != nil {
			_, _ = control.UpdateOperation(op.ID, OperationFailed, actionErr.Error(), nil)
			return
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "permission updated", map[string]any{"permission": value})
	}()
	return v1OperationFromRuntime(op), nil
}

func applyV1PermissionAction(control *ControlPlane, id, action string) (V1Permission, error) {
	if strings.HasPrefix(id, "approval:") {
		value, err := control.DecidePocketApproval(strings.TrimPrefix(id, "approval:"), action == "approve")
		if err != nil {
			return V1Permission{}, err
		}
		return v1PermissionFromApproval(value), nil
	}
	if strings.HasPrefix(id, "grant:") {
		grantID := strings.TrimPrefix(id, "grant:")
		var value Grant
		var err error
		if action == "revoke" {
			value, err = control.RevokeGrant(grantID)
		} else {
			value, err = control.SetGrantEnabled(grantID, action == "enable")
		}
		if err != nil {
			return V1Permission{}, err
		}
		return v1PermissionFromGrant(value), nil
	}
	grantID := strings.TrimPrefix(id, "pocket-grant:")
	var value LoadGrant
	var err error
	if action == "revoke" {
		value, err = control.RevokeLoadGrant(grantID)
	} else {
		value, err = control.SetLoadGrantEnabled(grantID, action == "enable")
	}
	if err != nil {
		return V1Permission{}, err
	}
	return v1PermissionFromLoadGrant(value), nil
}
