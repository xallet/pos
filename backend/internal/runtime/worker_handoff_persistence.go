package runtime

import (
	"database/sql"
	"errors"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
)

var ErrWorkerHandoffNotFound = errors.New("Worker handoff not found")

func (c *ControlPlane) SaveWorkerHandoff(value packageprotocol.WorkerHandoffRecord) error {
	if err := value.Validate(); err != nil {
		return err
	}
	return c.workerHandoffRepository().PutWorkerHandoff(value)
}

func (c *ControlPlane) GetWorkerHandoff(id string) (packageprotocol.WorkerHandoffRecord, error) {
	value, err := c.workerHandoffRepository().GetWorkerHandoff(strings.TrimSpace(id))
	if errors.Is(err, sql.ErrNoRows) {
		return value, ErrWorkerHandoffNotFound
	}
	if err != nil {
		return value, err
	}
	if err := value.Validate(); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return value, nil
}

func (c *ControlPlane) GetWorkerHandoffByIdempotency(key string) (packageprotocol.WorkerHandoffRecord, error) {
	value, err := c.workerHandoffRepository().GetWorkerHandoffByIdempotency(strings.TrimSpace(key))
	if errors.Is(err, sql.ErrNoRows) {
		return value, ErrWorkerHandoffNotFound
	}
	if err != nil {
		return value, err
	}
	if err := value.Validate(); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return value, nil
}

func (c *ControlPlane) ListWorkerHandoffs(limit int) ([]packageprotocol.WorkerHandoffRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	values, err := c.workerHandoffRepository().ListWorkerHandoffs(limit)
	if err != nil {
		return nil, err
	}
	for index := range values {
		if err := values[index].Validate(); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func (c *ControlPlane) UpdateWorkerHandoffStage(
	id string,
	stage packageprotocol.WorkerHandoffStage,
	reason string,
	retryable bool,
) (packageprotocol.WorkerHandoffRecord, error) {
	current, err := c.GetWorkerHandoff(id)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if err := packageprotocol.ValidateWorkerHandoffTransition(current.Stage, stage); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if err := c.workerHandoffRepository().UpdateWorkerHandoffStage(id, stage, reason, retryable, c.now()); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return c.GetWorkerHandoff(id)
}

func (c *ControlPlane) SetWorkerHandoffTargetLoad(id, targetLoadID string) (packageprotocol.WorkerHandoffRecord, error) {
	if strings.TrimSpace(targetLoadID) == "" {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("target Worker Load id is required")
	}
	if err := c.workerHandoffRepository().SetWorkerHandoffTargetLoad(id, targetLoadID, c.now()); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return c.GetWorkerHandoff(id)
}
