package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type deliveryInterfaceSource struct{ server *Server }

func (source deliveryInterfaceSource) ListDeliveries(_ context.Context) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListDeliveries()
	if err != nil {
		return deliverySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"deliveries": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source deliveryInterfaceSource) GetDelivery(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.GetDelivery(id)
	if err != nil {
		return deliverySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source deliveryInterfaceSource) ApproveDelivery(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	return source.mutateDelivery(id, func(control *ControlPlane, value string) (Delivery, error) {
		return control.ApproveDelivery(value)
	})
}

func (source deliveryInterfaceSource) RejectDelivery(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	return source.mutateDelivery(id, func(control *ControlPlane, value string) (Delivery, error) {
		return control.RejectDelivery(value)
	})
}

func (source deliveryInterfaceSource) RetryDelivery(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	return source.mutateDelivery(id, func(control *ControlPlane, value string) (Delivery, error) {
		return control.RetryDelivery(value)
	})
}

func (source deliveryInterfaceSource) mutateDelivery(id string, mutate func(*ControlPlane, string) (Delivery, error)) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := mutate(control, id)
	if err != nil {
		return deliverySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source deliveryInterfaceSource) controlPlane() (*ControlPlane, error) {
	return controlPlaneForServer(source.server, "delivery")
}

type quarantineInterfaceSource struct{ server *Server }

func (source quarantineInterfaceSource) ListQuarantine(_ context.Context) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListQuarantine()
	if err != nil {
		return quarantineSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"events": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source quarantineInterfaceSource) LinkQuarantined(_ context.Context, eventID string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input AccountLinkInput
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return quarantineSourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.LinkQuarantined(eventID, input)
	if err != nil {
		return quarantineSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source quarantineInterfaceSource) controlPlane() (*ControlPlane, error) {
	return controlPlaneForServer(source.server, "quarantine")
}

func deliverySourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

func quarantineSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.DeliverySource = deliveryInterfaceSource{}
var _ httpinterface.QuarantineSource = quarantineInterfaceSource{}
