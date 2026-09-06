package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type pairingInterfaceSource struct{ server *Server }

func (source pairingInterfaceSource) CreatePairingToken(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("pairing source unavailable")
	}
	var input PairingTokenInput
	if err := decodePairingBody(body, &input); err != nil {
		return pairingSourceError(http.StatusBadRequest, "invalid pairing token payload"), nil
	}
	if err := validatePairingTokenInput(input); err != nil {
		return pairingSourceError(http.StatusBadRequest, err.Error()), nil
	}
	if control := source.server.store.ControlPlane(); control != nil {
		if entity, err := control.GetEntity(); err == nil && entity.ID != input.EntityID {
			return pairingSourceError(http.StatusConflict, "pairing entity does not match authoritative entity"), nil
		}
	}
	token, err := source.server.store.CreatePairingToken(input)
	if err != nil {
		return pairingSourceError(http.StatusInternalServerError, err.Error()), nil
	}
	payload, err := json.Marshal(token)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func (source pairingInterfaceSource) ClaimPairing(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("pairing source unavailable")
	}
	var input PairingClaimInput
	if err := decodePairingBody(body, &input); err != nil {
		return pairingSourceError(http.StatusBadRequest, "invalid pairing claim payload"), nil
	}
	if input.Token == "" {
		return pairingSourceError(http.StatusBadRequest, "token is required"), nil
	}
	if err := validateNodeInput(input.Node); err != nil {
		return pairingSourceError(http.StatusBadRequest, err.Error()), nil
	}
	control := source.server.store.ControlPlane()
	if control != nil {
		if entity, err := control.GetEntity(); err == nil && entity.ID != input.Node.EntityID {
			return pairingSourceError(http.StatusConflict, "pairing entity does not match authoritative entity"), nil
		}
	}
	token, enrollment := source.server.store.pairingToken(input.Token)
	node, err := source.server.store.ClaimPairingToken(input)
	if err != nil {
		return pairingClaimError(err), nil
	}
	guestComputerID := ""
	if enrollment && token.Purpose == guestEnrollmentPurpose {
		token.PairedNodeID = node.NodeID
		if control == nil {
			return pairingSourceError(http.StatusServiceUnavailable, "guest enrollment requires routing"), nil
		}
		guest, err := control.AdmitLocalGuestEnrollment(token, node)
		if err != nil {
			return pairingSourceError(http.StatusConflict, err.Error()), nil
		}
		source.server.supervisor.ClearVirtualMachineGuestEnrollment(guest.VirtualizerLoadID)
		node, _ = source.server.store.GetNode(node.NodeID)
		guestComputerID = token.GuestComputerID
		source.server.supervisor.WakeReconciler()
	}
	payload, err := json.Marshal(PairingClaimResult{
		Node:            node,
		Discovery:       source.server.discovery(),
		SyncCursor:      node.SyncCursor,
		GuestComputerID: guestComputerID,
	})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func decodePairingBody(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	return decoder.Decode(value)
}

func pairingClaimError(err error) httpinterface.InterfaceResponse {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrPairingTokenNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrPairingTokenUsed):
		status = http.StatusConflict
	case errors.Is(err, ErrPairingTokenExpired),
		errors.Is(err, ErrPairingRoleNotAllowed),
		errors.Is(err, ErrPairingEntityMismatch),
		errors.Is(err, ErrPairingSignatureInvalid):
		status = http.StatusBadRequest
	}
	return pairingSourceError(status, err.Error())
}

func pairingSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.PairingSource = pairingInterfaceSource{}
