package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type ingressInterfaceSource struct{ server *Server }

func (source ingressInterfaceSource) ListIngresses(_ context.Context) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("ingress source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	values, err := control.ListEntityIngresses()
	if err != nil {
		return ingressSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"ingresses": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source ingressInterfaceSource) CreateIngress(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("ingress source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	var input EntityIngressInput
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return ingressSourceError(http.StatusBadRequest, "invalid ingress payload"), nil
	}
	value, err := control.UpsertEntityIngress(input)
	if err != nil {
		return ingressSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func ingressSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.IngressSource = ingressInterfaceSource{}
