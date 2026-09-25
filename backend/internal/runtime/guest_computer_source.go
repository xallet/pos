package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type guestComputerInterfaceSource struct{ server *Server }

func (source guestComputerInterfaceSource) control() (*ControlPlane, LocalNodeIdentityView, error) {
	if source.server == nil || source.server.store == nil {
		return nil, LocalNodeIdentityView{}, errors.New("guest Computer source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, LocalNodeIdentityView{}, errors.New("routing unavailable")
	}
	identity, err := source.server.store.LocalIdentity()
	if err != nil {
		return nil, LocalNodeIdentityView{}, err
	}
	return control, identity, nil
}

func (source guestComputerInterfaceSource) CreateGuestEnrollment(_ context.Context, request httpinterface.GuestComputerRequest) (httpinterface.InterfaceResponse, error) {
	control, identity, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	if identity.NodeID != request.NodeID {
		return guestComputerSourceError(http.StatusBadRequest, "guest enrollment must be managed by the local Computer"), nil
	}
	if source.server.controlAdvertiseURL == "" {
		return guestComputerSourceError(http.StatusConflict, "guest enrollment requires a configured control advertise URL"), nil
	}
	var input GuestEnrollmentInput
	if err := decodeGuestComputerBody(request.Body, &input); err != nil {
		return guestComputerSourceError(http.StatusBadRequest, "invalid guest enrollment request"), nil
	}
	token, err := control.CreateLocalGuestEnrollment(request.GuestID, input.TTLSeconds)
	if err != nil {
		return guestComputerSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return guestComputerSourceJSON(http.StatusCreated, GuestEnrollmentBootstrap{
		Token: token.Token, EntityID: token.EntityID, ParentNodeID: token.ParentNodeID,
		GuestComputerID: token.GuestComputerID,
		ClaimURL:        strings.TrimRight(source.server.controlAdvertiseURL, "/") + peerPairingClaimPath,
		InventoryURL:    strings.TrimRight(source.server.controlAdvertiseURL, "/") + guestInventoryBasePath + "/" + url.PathEscape(token.ParentNodeID) + "/" + url.PathEscape(token.GuestComputerID),
		ExpiresAt:       token.ExpiresAt,
	})
}

func (source guestComputerInterfaceSource) AcceptGuestInventory(_ context.Context, request httpinterface.GuestComputerRequest) (httpinterface.InterfaceResponse, error) {
	control, identity, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	if identity.NodeID != request.NodeID {
		return guestComputerSourceError(http.StatusBadRequest, "guest inventory must be submitted to its local parent Computer"), nil
	}
	var input GuestInventoryAdmissionInput
	if err := decodeGuestComputerBody(request.Body, &input); err != nil {
		return guestComputerSourceError(http.StatusBadRequest, "invalid guest inventory request"), nil
	}
	node, found := source.server.store.GetNode(input.SourceNodeID)
	if !found {
		return guestComputerSourceError(http.StatusNotFound, "guest inventory source node not found"), nil
	}
	if err := verifyGuestInventoryAdmission(node, request.GuestID, input); err != nil {
		return guestComputerSourceError(http.StatusBadRequest, err.Error()), nil
	}
	if err := control.AcceptLocalGuestEnrollmentInventory(request.GuestID, input.SourceNodeID, input.Inventory); err != nil {
		return guestComputerSourceError(routingErrorStatus(err), err.Error()), nil
	}
	source.server.supervisor.WakeReconciler()
	return guestComputerSourceJSON(http.StatusAccepted, map[string]any{"accepted": true, "guestComputerId": request.GuestID, "nodeId": input.SourceNodeID})
}

func (source guestComputerInterfaceSource) BindGuestComputer(_ context.Context, request httpinterface.GuestComputerRequest) (httpinterface.InterfaceResponse, error) {
	control, identity, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	if identity.NodeID != request.NodeID {
		return guestComputerSourceError(http.StatusBadRequest, "guest binding must be managed by the local Computer"), nil
	}
	var input GuestComputerBindingInput
	if err := decodeGuestComputerBody(request.Body, &input); err != nil {
		return guestComputerSourceError(http.StatusBadRequest, "invalid guest binding request"), nil
	}
	guest, err := control.BindLocalGuestComputer(request.GuestID, input.HostNodeID)
	if err != nil {
		return guestComputerSourceError(routingErrorStatus(err), err.Error()), nil
	}
	source.server.supervisor.WakeReconciler()
	return guestComputerSourceJSON(http.StatusOK, guest)
}

func (source guestComputerInterfaceSource) ResolveGuestOCI(_ context.Context, request httpinterface.GuestComputerRequest) (httpinterface.InterfaceResponse, error) {
	control, identity, err := source.control()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	if identity.NodeID != request.NodeID {
		return guestComputerSourceError(http.StatusBadRequest, "guest resolution must be requested from the local Computer"), nil
	}
	resolved, err := control.ResolveGuestOCIContainerRuntime(request.GuestID, EngineID(request.EngineID))
	if err != nil {
		return guestComputerSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return guestComputerSourceJSON(http.StatusOK, resolved)
}

func decodeGuestComputerBody(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func guestComputerSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func guestComputerSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.GuestComputerSource = guestComputerInterfaceSource{}
