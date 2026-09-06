package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type linkCommandInterfaceSource struct{ server *Server }

func (source linkCommandInterfaceSource) PollLinkCommands(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	control, ok := source.linkControl()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("Link command interface unavailable")
	}
	var input LinkCommandPollInput
	if err := decodeLinkCommandPayload(body, &input); err != nil {
		return linkCommandSourceError(http.StatusBadRequest, "invalid Link command poll payload"), nil
	}
	commands, err := control.PollLinkCommands(input)
	if err != nil {
		return linkCommandSourceError(http.StatusForbidden, err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"commands": commands})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source linkCommandInterfaceSource) CompleteLinkCommand(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	control, ok := source.linkControl()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("Link command interface unavailable")
	}
	var input LinkCommandResultInput
	if err := decodeLinkCommandPayload(body, &input); err != nil {
		return linkCommandSourceError(http.StatusBadRequest, "invalid Link command result payload"), nil
	}
	if err := control.CompleteLinkCommand(input); err != nil {
		return linkCommandSourceError(http.StatusForbidden, err.Error()), nil
	}
	payload, err := json.Marshal(map[string]bool{"ok": true})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source linkCommandInterfaceSource) linkControl() (*ControlPlane, bool) {
	if source.server == nil || source.server.store == nil {
		return nil, false
	}
	return source.server.routing()
}

func decodeLinkCommandPayload(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func linkCommandSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LinkCommandSource = linkCommandInterfaceSource{}
