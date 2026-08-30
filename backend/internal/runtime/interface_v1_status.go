package runtime

import (
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Status exposes the small product state needed by headless clients before
// an Entity exists. The local peer identity is stable installation identity;
// presenting its Node ID here does not make it an Entity member.
func (f serverInterfaceFacade) V1Status() (httpinterface.V1Status, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Status{}, ErrControlPlaneNotConfigured
	}
	identity, err := f.server.store.LocalIdentity()
	if err != nil {
		return httpinterface.V1Status{}, err
	}
	value := httpinterface.V1Status{
		Ownership:      "unowned",
		Mode:           "observe",
		ComputerID:     identity.NodeID,
		AllowedActions: []string{"refresh_computer", "establish_entity", "recover_entity"},
	}
	if inventory, inventoryErr := control.GetHostRuntimeInventory(identity.NodeID); inventoryErr == nil {
		value.ObservedAt = inventory.ObservedAt
	}
	entity, err := control.GetEntity()
	if errors.Is(err, ErrControlPlaneNotConfigured) {
		return value, nil
	}
	if err != nil {
		return httpinterface.V1Status{}, err
	}
	value.Ownership = "owned"
	value.Mode = "control"
	value.EntityID = entity.ID
	value.AllowedActions = []string{"manage_pockets", "manage_permissions", "pair_connections", "control_workers"}
	return value, nil
}
