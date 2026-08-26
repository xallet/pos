package runtime

import (
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Operation projects one durable operation into the public HTTP model. The
// Interface Package receives no ControlPlane or kernel operation record.
func (f serverInterfaceFacade) V1Operation(id string) (httpinterface.V1Operation, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Operation{}, false, errors.New("xallet control plane is unavailable")
	}
	value, err := control.GetOperation(id)
	if errors.Is(err, ErrOperationNotFound) {
		return httpinterface.V1Operation{}, false, nil
	}
	if err != nil {
		return httpinterface.V1Operation{}, false, err
	}
	return v1OperationFromRuntime(value), true, nil
}

func v1OperationFromRuntime(value Operation) httpinterface.V1Operation {
	return httpinterface.V1Operation{
		ID: value.ID, EntityID: value.EntityID, Kind: value.Kind, Subject: value.Subject,
		Status: string(value.Status), Message: value.Message, Result: cloneV1OperationResult(value.Result),
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, CompletedAt: value.CompletedAt,
	}
}

func cloneV1OperationResult(value map[string]any) map[string]any {
	if value == nil {
		return nil
	}
	result := make(map[string]any, len(value))
	for key, item := range value {
		result[key] = item
	}
	return result
}
