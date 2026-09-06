package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type entityInterfaceSource struct{ server *Server }

func (source entityInterfaceSource) GetEntity(_ context.Context) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("entity source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	value, err := control.GetEntity()
	if err != nil {
		return entitySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source entityInterfaceSource) PutEntity(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("entity source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	var input EntityInput
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return entitySourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	value, err := control.PutEntity(input)
	if err != nil {
		return entitySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func entitySourceError(status int, message string) httpinterface.InterfaceResponse {
	return httpinterface.InterfaceResponse{Payload: json.RawMessage(`{"error":"` + jsonEscape(message) + `"}`), Status: status}
}

func jsonEscape(value string) string {
	encoded, _ := json.Marshal(value)
	if len(encoded) >= 2 {
		return string(encoded[1 : len(encoded)-1])
	}
	return ""
}

var _ httpinterface.EntitySource = entityInterfaceSource{}
