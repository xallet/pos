package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	httpinterface "github.com/xallet/xallet/interfaces/http"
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
	result, err := source.server.acceptPairingClaim(input)
	if err != nil {
		return pairingClaimResponseError(err), nil
	}
	payload, err := json.Marshal(result)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

// acceptPairingClaim is the transport-neutral pairing admission path. HTTP
// pairing and the one-time guest Node-control ceremony share exactly the same
// token, signature, topology, trust, and durable gateway-result rules.
func (s *Server) acceptPairingClaim(input PairingClaimInput) (PairingClaimResult, error) {
	if s == nil || s.store == nil {
		return PairingClaimResult{}, errors.New("pairing source unavailable")
	}
	if input.Token == "" {
		return PairingClaimResult{}, httpError("token is required")
	}
	if err := validateNodeInput(input.Node); err != nil {
		return PairingClaimResult{}, err
	}
	control := s.store.ControlPlane()
	if control != nil {
		if entity, err := control.GetEntity(); err == nil && entity.ID != input.Node.EntityID {
			return PairingClaimResult{}, errors.New("pairing entity does not match authoritative entity")
		}
	}
	token, enrollment := s.store.pairingToken(input.Token)
	node, err := s.store.ClaimPairingToken(input)
	if err != nil {
		return PairingClaimResult{}, err
	}
	guestComputerID := ""
	if enrollment && token.Purpose == guestEnrollmentPurpose {
		token.PairedNodeID = node.NodeID
		if control == nil {
			return PairingClaimResult{}, errors.New("guest enrollment requires routing")
		}
		guest, err := control.AdmitLocalGuestEnrollment(token, node)
		if err != nil {
			return PairingClaimResult{}, err
		}
		if s.supervisor != nil {
			s.supervisor.ClearVirtualMachineGuestEnrollment(guest.VirtualizerLoadID)
		}
		node, _ = s.store.GetNode(node.NodeID)
		guestComputerID = token.GuestComputerID
		if s.supervisor != nil {
			s.supervisor.WakeReconciler()
		}
	}
	var gatewayNode *NodeRecord
	if isRuntimePeer(node) {
		gatewayNode, err = s.gatewayNodeForRuntimePairing(token)
		if err != nil {
			return PairingClaimResult{}, err
		}
	}
	return PairingClaimResult{
		Node:            node,
		GatewayNode:     gatewayNode,
		Discovery:       s.discovery(),
		SyncCursor:      node.SyncCursor,
		GuestComputerID: guestComputerID,
	}, nil
}

// gatewayNodeForRuntimePairing returns the public certificate-pinned identity
// the joining xalletd must retain to authenticate its pairing gateway over
// Node RPC. It deliberately returns only a public Node record.
func (source pairingInterfaceSource) gatewayNodeForRuntimePairing(token PairingToken) (*NodeRecord, error) {
	if source.server == nil {
		return nil, errors.New("pairing source unavailable")
	}
	return source.server.gatewayNodeForRuntimePairing(token)
}

func (s *Server) gatewayNodeForRuntimePairing(token PairingToken) (*NodeRecord, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("pairing source unavailable")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return nil, err
	}
	if token.GatewayNodeID != "" && token.GatewayNodeID != identity.NodeID {
		return nil, errors.New("pairing token gateway does not match the local Node")
	}
	if node, found := s.store.GetNode(identity.NodeID); found {
		if node.EntityID != token.EntityID {
			return nil, errors.New("pairing gateway does not belong to the pairing entity")
		}
		if node.PublicKey != "" && node.PublicKey != identity.PublicKey {
			return nil, errors.New("pairing gateway public key does not match the local Node identity")
		}
		if node.RPCCertificate == "" {
			// An existing runtime may have published its Node record before the
			// Node-control certificate was introduced. The protected local key
			// remains authoritative for that same local Node ID, so backfill only
			// this public certificate and never replace a non-empty pin.
			node.PublicKey = identity.PublicKey
			node.RPCCertificate = identity.RPCCertificate
			updated, updateErr := s.store.UpsertNode(nodeRecordInput(node))
			if updateErr != nil {
				return nil, fmt.Errorf("persist pairing gateway RPC certificate: %w", updateErr)
			}
			node = updated
		}
		if err := validateRuntimeNodeRecordRPCCertificate(node); err != nil {
			return nil, fmt.Errorf("validate pairing gateway RPC certificate: %w", err)
		}
		return &node, nil
	}
	// A freshly claimed Entity may issue a token before its first inventory
	// publish. The identity itself remains sufficient to transfer the exact
	// public certificate; normal inventory publication will materialize the
	// full Node record immediately afterwards.
	node := NodeRecord{
		NodeID: identity.NodeID, EntityID: token.EntityID, NodeKind: NodeKindHost,
		PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: string(s.host),
		PublicKey: identity.PublicKey, RPCCertificate: identity.RPCCertificate,
		TrustLevel: NodeTrustTrusted, RegisteredAt: identity.CreatedAt, UpdatedAt: identity.CreatedAt,
	}
	if node.RPCCertificate == "" {
		return nil, errors.New("pairing gateway has no RPC certificate")
	}
	return &node, nil
}

func pairingClaimResponseError(err error) httpinterface.InterfaceResponse {
	switch {
	case errors.Is(err, ErrPairingTokenNotFound), errors.Is(err, ErrPairingTokenUsed),
		errors.Is(err, ErrPairingTokenExpired), errors.Is(err, ErrPairingRoleNotAllowed),
		errors.Is(err, ErrPairingEntityMismatch), errors.Is(err, ErrPairingSignatureInvalid),
		errors.Is(err, ErrPairingCertificateInvalid):
		return pairingClaimError(err)
	}
	var requestErr httpError
	if errors.As(err, &requestErr) {
		return pairingSourceError(http.StatusBadRequest, err.Error())
	}
	if strings.Contains(err.Error(), "authoritative entity") || strings.Contains(err.Error(), "guest enrollment") {
		return pairingSourceError(http.StatusConflict, err.Error())
	}
	return pairingSourceError(http.StatusInternalServerError, err.Error())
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
		errors.Is(err, ErrPairingSignatureInvalid),
		errors.Is(err, ErrPairingCertificateInvalid):
		status = http.StatusBadRequest
	}
	return pairingSourceError(status, err.Error())
}

func pairingSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.PairingSource = pairingInterfaceSource{}
