package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type loadVMSnapshotInterfaceSource struct{ server *Server }

func (source loadVMSnapshotInterfaceSource) ListVMSnapshots(ctx context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	names, err := source.server.supervisor.VMSnapshotList(ctx, load)
	if err != nil {
		return loadVMSnapshotSourceError(http.StatusBadRequest, err.Error()), nil
	}
	return loadVMSnapshotSourceJSON(http.StatusOK, map[string]any{"loadId": load.ID, "snapshots": names})
}

func (source loadVMSnapshotInterfaceSource) CreateVMSnapshot(ctx context.Context, request httpinterface.LoadVMSnapshotRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	var input struct {
		Name string `json:"name"`
	}
	if err := decoder.Decode(&input); err != nil {
		return loadVMSnapshotSourceError(http.StatusBadRequest, "invalid snapshot payload"), nil
	}
	if err := source.server.supervisor.VMCreateSnapshot(ctx, load, input.Name); err != nil {
		return loadVMSnapshotSourceError(http.StatusBadRequest, err.Error()), nil
	}
	return loadVMSnapshotSourceJSON(http.StatusCreated, map[string]string{"snapshot": input.Name})
}

func (source loadVMSnapshotInterfaceSource) RestoreVMSnapshot(ctx context.Context, request httpinterface.LoadVMSnapshotRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	if err := source.server.supervisor.VMRestoreSnapshot(ctx, load, request.Snapshot); err != nil {
		return loadVMSnapshotSourceError(http.StatusBadRequest, err.Error()), nil
	}
	return loadVMSnapshotSourceJSON(http.StatusOK, map[string]string{"restored": request.Snapshot})
}

func (source loadVMSnapshotInterfaceSource) load(id string) (Manifest, *httpinterface.InterfaceResponse) {
	if source.server == nil || source.server.store == nil {
		response := loadVMSnapshotSourceError(http.StatusServiceUnavailable, "VM snapshot source unavailable")
		return Manifest{}, &response
	}
	load, ok := source.server.store.GetRuntimeManifest(id)
	if !ok {
		response := loadVMSnapshotSourceError(http.StatusNotFound, "Load not found")
		return Manifest{}, &response
	}
	return load, nil
}

func loadVMSnapshotSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func loadVMSnapshotSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LoadVMSnapshotSource = loadVMSnapshotInterfaceSource{}
