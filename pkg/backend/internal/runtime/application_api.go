package runtime

import (
	"context"
)

func (s *Server) publishRuntimeInventory(ctx context.Context, inventories []EngineInventory) error {
	control := s.store.ControlPlane()
	if control == nil {
		return nil
	}
	value, err := control.PublishLocalRuntimeInventoryContext(ctx, inventories)
	if err != nil {
		return err
	}
	value, err = control.ObserveLocalOCIResources(ctx, s.containerEngines)
	if err != nil {
		return err
	}
	_ = s.publishRemoteTransportEndpoints(control, value.NodeID)
	// A newly observed OCI runtime can make a blocked Pocket runnable, or
	// make its current execution foundation unavailable. Do not wait for
	// the periodic tick after an explicit engine refresh.
	s.supervisor.WakeReconciler()
	return nil
}
