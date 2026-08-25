package kernel

import (
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
)

var _ WorkerHandoffStore = workerHandoffStoreProbe{}

type workerHandoffStoreProbe struct{}

func (workerHandoffStoreProbe) GetWorkerHandoff(string) (packageprotocol.WorkerHandoffRecord, error) {
	return packageprotocol.WorkerHandoffRecord{}, nil
}

func (workerHandoffStoreProbe) GetWorkerHandoffByIdempotency(string) (packageprotocol.WorkerHandoffRecord, error) {
	return packageprotocol.WorkerHandoffRecord{}, nil
}

func (workerHandoffStoreProbe) ListWorkerHandoffs(int) ([]packageprotocol.WorkerHandoffRecord, error) {
	return nil, nil
}

func (workerHandoffStoreProbe) PutWorkerHandoff(packageprotocol.WorkerHandoffRecord) error {
	return nil
}

func (workerHandoffStoreProbe) UpdateWorkerHandoffStage(string, packageprotocol.WorkerHandoffStage, string, bool, time.Time) error {
	return nil
}

func (workerHandoffStoreProbe) SetWorkerHandoffTargetLoad(string, string, time.Time) error {
	return nil
}
