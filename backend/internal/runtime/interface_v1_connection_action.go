package runtime

import (
	"encoding/json"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1ConnectionAction runs start-pairing or claim-pairing through the runtime's
// existing admission policy and returns public operation/result projections.
func (f serverInterfaceFacade) V1ConnectionAction(input httpinterface.V1ActionInput) (httpinterface.V1PairingActionResult, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1PairingActionResult{}, errors.New("xallet control plane is unavailable")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return httpinterface.V1PairingActionResult{}, err
	}
	switch input.Action {
	case "start-pairing":
		var pairingInput PairingTokenInput
		if len(input.Input) > 0 && json.Unmarshal(input.Input, &pairingInput) != nil {
			return httpinterface.V1PairingActionResult{}, errors.New("invalid pairing input")
		}
		pairingInput.EntityID = entity.ID
		token, err := f.server.store.CreatePairingToken(pairingInput)
		if err != nil {
			return httpinterface.V1PairingActionResult{}, err
		}
		op, err := control.CreateOperation("connection.start-pairing", "connection:pending")
		if err != nil {
			return httpinterface.V1PairingActionResult{}, err
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "pairing is ready", map[string]any{"expiresAt": token.ExpiresAt})
		return httpinterface.V1PairingActionResult{Operation: v1OperationFromRuntime(op), Pairing: pairingTokenProjection(token)}, nil

	case "claim-pairing":
		var claimInput PairingClaimInput
		if len(input.Input) == 0 || json.Unmarshal(input.Input, &claimInput) != nil || claimInput.Token == "" || validateNodeInput(claimInput.Node) != nil {
			return httpinterface.V1PairingActionResult{}, errors.New("valid pairing claim input is required")
		}
		if claimInput.Node.EntityID != entity.ID {
			return httpinterface.V1PairingActionResult{}, errors.New("pairing entity does not match this Xallet")
		}
		peer, err := f.server.store.ClaimPairingToken(claimInput)
		if err != nil {
			return httpinterface.V1PairingActionResult{}, err
		}
		node, found := f.server.store.GetNodeTopology(peer.NodeID)
		if !found {
			return httpinterface.V1PairingActionResult{}, errors.New("paired peer could not be attached to a Node")
		}
		connection := v1ConnectionFromNodeTopology(node)
		op, err := control.CreateOperation("connection.claim-pairing", "connection:"+connection.ID)
		if err != nil {
			return httpinterface.V1PairingActionResult{}, err
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "device paired", map[string]any{"connection": connection})
		return httpinterface.V1PairingActionResult{Operation: v1OperationFromRuntime(op), Connection: &connection}, nil
	default:
		return httpinterface.V1PairingActionResult{}, errors.New("unsupported connection action")
	}
}

func pairingTokenProjection(value PairingToken) *httpinterface.V1PairingToken {
	roles := make([]string, 0, len(value.AllowedPeerRoles))
	for _, role := range value.AllowedPeerRoles {
		roles = append(roles, string(role))
	}
	return &httpinterface.V1PairingToken{
		Token: value.Token, EntityID: value.EntityID, AllowedPeerRoles: roles, Purpose: value.Purpose,
		ParentNodeID: value.ParentNodeID, GuestComputerID: value.GuestComputerID, GatewayNodeID: value.GatewayNodeID,
		CreatedAt: value.CreatedAt, ExpiresAt: value.ExpiresAt, UsedAt: value.UsedAt, PairedNodeID: value.PairedNodeID,
	}
}
