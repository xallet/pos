package runtime

import (
	"context"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

// V1WorkerHandoffs exposes only handoffs belonging to the current Entity.
// Visibility and durable state remain kernel/runtime policy; the HTTP
// Interface Package receives public wire projections.
func (f serverInterfaceFacade) V1WorkerHandoffs() ([]httpinterface.V1WorkerHandoff, error) {
	control, ok := f.server.routing()
	if !ok {
		return nil, errors.New("xallet control plane is unavailable")
	}
	values, err := control.ListWorkerHandoffs(100)
	if err != nil {
		return nil, err
	}
	result := make([]httpinterface.V1WorkerHandoff, 0, len(values))
	for _, value := range values {
		if !workerHandoffVisible(f.server, control, value) {
			continue
		}
		projection, err := v1WorkerHandoffFromRuntime(value)
		if err != nil {
			return nil, err
		}
		result = append(result, projection)
	}
	return result, nil
}

func (f serverInterfaceFacade) V1WorkerHandoff(id string) (httpinterface.V1WorkerHandoff, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1WorkerHandoff{}, false, errors.New("xallet control plane is unavailable")
	}
	value, err := control.GetWorkerHandoff(id)
	if errors.Is(err, ErrWorkerHandoffNotFound) {
		return httpinterface.V1WorkerHandoff{}, false, nil
	}
	if err != nil {
		return httpinterface.V1WorkerHandoff{}, false, err
	}
	if !workerHandoffVisible(f.server, control, value) {
		return httpinterface.V1WorkerHandoff{}, false, nil
	}
	projection, err := v1WorkerHandoffFromRuntime(value)
	if err != nil {
		return httpinterface.V1WorkerHandoff{}, false, err
	}
	return projection, true, nil
}

func (f serverInterfaceFacade) V1WorkerHandoffAction(ctx context.Context, id string, input httpinterface.V1ActionInput) (httpinterface.V1WorkerHandoff, error) {
	if input.Action != "cancel" && input.Action != "resume" {
		return httpinterface.V1WorkerHandoff{}, errors.New("Worker handoff actions are cancel or resume")
	}
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1WorkerHandoff{}, errors.New("xallet control plane is unavailable")
	}
	record, err := control.GetWorkerHandoff(id)
	if errors.Is(err, ErrWorkerHandoffNotFound) {
		return httpinterface.V1WorkerHandoff{}, errors.New("Worker handoff not found")
	}
	if err != nil {
		return httpinterface.V1WorkerHandoff{}, err
	}
	if !workerHandoffVisible(f.server, control, record) {
		return httpinterface.V1WorkerHandoff{}, errors.New("Worker handoff not found")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var updated packageprotocol.WorkerHandoffRecord
	switch input.Action {
	case "cancel":
		if record.Stage != packageprotocol.WorkerHandoffRequested && record.Stage != packageprotocol.WorkerHandoffPrepared {
			return httpinterface.V1WorkerHandoff{}, errors.New("Only a requested or prepared Worker handoff can be cancelled")
		}
		updated, err = f.server.cancelWorkerHandoff(ctx, control, record)
	case "resume":
		if record.Stage != packageprotocol.WorkerHandoffSourceStopped {
			return httpinterface.V1WorkerHandoff{}, errors.New("Only a source-stopped Worker handoff can be resumed")
		}
		updated, err = f.server.resumeWorkerHandoff(ctx, control, record)
	}
	if err != nil {
		return httpinterface.V1WorkerHandoff{}, err
	}
	return v1WorkerHandoffFromRuntime(updated)
}

func workerHandoffVisible(server *Server, control *ControlPlane, record packageprotocol.WorkerHandoffRecord) bool {
	entity, err := control.GetEntity()
	if err != nil {
		return false
	}
	source, sourceFound := server.store.GetNode(record.SourceNodeID)
	target, targetFound := server.store.GetNode(record.TargetNodeID)
	return sourceFound && targetFound && source.EntityID == entity.ID && target.EntityID == entity.ID
}

func v1WorkerHandoffFromRuntime(value packageprotocol.WorkerHandoffRecord) (httpinterface.V1WorkerHandoff, error) {
	var checkpoint *httpinterface.V1WorkerCheckpoint
	if value.Checkpoint != nil {
		checkpoint = &httpinterface.V1WorkerCheckpoint{
			Protocol: value.Checkpoint.Protocol, Version: value.Checkpoint.Version, WorkerID: value.Checkpoint.WorkerID,
			PackageID: value.Checkpoint.PackageID, ContentType: value.Checkpoint.ContentType, Digest: value.Checkpoint.Digest,
			Data: append([]byte(nil), value.Checkpoint.Data...),
		}
	}
	return httpinterface.V1WorkerHandoff{
		PocketID: value.PocketID, ItemID: value.ItemID, ApprovalID: value.ApprovalID, ID: value.ID,
		Protocol: value.Protocol, RequestID: value.RequestID, IdempotencyKey: value.IdempotencyKey,
		WorkerID: value.WorkerID, PackageID: value.PackageID, SourceNodeID: value.SourceNodeID,
		TargetNodeID: value.TargetNodeID, Mode: string(value.Mode), Stage: string(value.Stage),
		TargetLoadID: value.TargetLoadID, Reason: value.Reason, Retryable: value.Retryable,
		Checkpoint: checkpoint, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt,
	}, nil
}
