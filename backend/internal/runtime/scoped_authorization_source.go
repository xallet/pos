package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type scopedAuthorizationInterfaceSource struct{ server *Server }

func (source scopedAuthorizationInterfaceSource) control() (*ControlPlane, error) {
	if source.server == nil || source.server.store == nil {
		return nil, errors.New("authorization source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	return control, nil
}

func (source scopedAuthorizationInterfaceSource) ListScopedGrants(_ context.Context, request httpinterface.ScopedAuthorizationRequest) (httpinterface.InterfaceResponse, error) {
	control, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListPocketGrants()
	if err != nil {
		return scopedAuthorizationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	filtered := make([]PocketGrant, 0, len(values))
	for _, value := range values {
		if scopedAuthorizationMatchesGrant(value, request.Scope, request.SubjectID) {
			filtered = append(filtered, value)
		}
	}
	return scopedAuthorizationSourceJSON(http.StatusOK, map[string]any{"grants": filtered})
}

func (source scopedAuthorizationInterfaceSource) CreateScopedGrant(_ context.Context, request httpinterface.ScopedAuthorizationRequest) (httpinterface.InterfaceResponse, error) {
	var input PocketGrantInput
	if err := decodeScopedAuthorizationBody(request.Body, &input); err != nil {
		return scopedAuthorizationSourceError(http.StatusBadRequest, "invalid grant request: "+err.Error()), nil
	}
	if request.Scope == "load" {
		if input.LoadID != "" && input.LoadID != request.SubjectID {
			return scopedAuthorizationSourceError(http.StatusBadRequest, "loadId does not match route"), nil
		}
		input.LoadID = request.SubjectID
	} else {
		if input.PocketID != "" && input.PocketID != request.SubjectID {
			return scopedAuthorizationSourceError(http.StatusBadRequest, "pocketId does not match route"), nil
		}
		input.PocketID = request.SubjectID
	}
	control, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertPocketGrant(input)
	if err != nil {
		return scopedAuthorizationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return scopedAuthorizationSourceJSON(http.StatusCreated, value)
}

func (source scopedAuthorizationInterfaceSource) ListScopedApprovals(_ context.Context, request httpinterface.ScopedAuthorizationRequest) (httpinterface.InterfaceResponse, error) {
	control, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListPocketApprovals()
	if err != nil {
		return scopedAuthorizationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	filtered := make([]PocketApproval, 0, len(values))
	for _, value := range values {
		if (request.Scope == "load" && value.LoadID == request.SubjectID) || (request.Scope == "pocket" && value.PocketID == request.SubjectID) {
			filtered = append(filtered, value)
		}
	}
	return scopedAuthorizationSourceJSON(http.StatusOK, map[string]any{"approvals": filtered})
}

func (source scopedAuthorizationInterfaceSource) DecideScopedApproval(_ context.Context, request httpinterface.ScopedAuthorizationRequest) (httpinterface.InterfaceResponse, error) {
	control, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.GetLoadApproval(request.ApprovalID)
	if err != nil {
		return scopedAuthorizationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if (request.Scope == "load" && value.LoadID != request.SubjectID) || (request.Scope == "pocket" && value.PocketID != request.SubjectID) {
		return scopedAuthorizationSourceError(http.StatusNotFound, "approval not found"), nil
	}
	value, err = control.DecidePocketApproval(request.ApprovalID, request.Decision == "approve")
	if err != nil {
		return scopedAuthorizationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return scopedAuthorizationSourceJSON(http.StatusOK, value)
}

func scopedAuthorizationMatchesGrant(value PocketGrant, scope, subjectID string) bool {
	return (scope == "load" && value.LoadID == subjectID) || (scope == "pocket" && value.PocketID == subjectID)
}

func decodeScopedAuthorizationBody(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func scopedAuthorizationSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func scopedAuthorizationSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.ScopedAuthorizationSource = scopedAuthorizationInterfaceSource{}
