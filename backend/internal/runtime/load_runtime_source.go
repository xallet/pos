package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	"github.com/google/uuid"
)

type loadRuntimeInterfaceSource struct{ server *Server }

func (source loadRuntimeInterfaceSource) GetLoadLogs(ctx context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, errResponse := source.load(id)
	if errResponse != nil {
		return *errResponse, nil
	}
	state, _ := source.server.store.Get(load.ID)
	logs := append([]string(nil), state.Logs...)
	if driver, err := source.server.supervisor.driverFor(load); err == nil && driver.Kind == DriverOCI {
		if output, err := source.server.supervisor.ociLogs(ctx, load.ID, 200); err == nil && strings.TrimSpace(output) != "" {
			logs = append(logs, output)
		}
	}
	payload, err := json.Marshal(map[string]any{"loadId": load.ID, "logs": logs})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source loadRuntimeInterfaceSource) SetLoadDesired(ctx context.Context, request httpinterface.LoadDesiredRequest) (httpinterface.InterfaceResponse, error) {
	load, errResponse := source.load(request.ID)
	if errResponse != nil {
		return *errResponse, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	var input struct {
		Status LoadStatus `json:"status"`
	}
	if err := decoder.Decode(&input); err != nil {
		return loadSourceError(http.StatusBadRequest, "invalid desired-state payload"), nil
	}
	state, err := source.server.supervisor.SetDesired(load, input.Status)
	if err != nil {
		payload, marshalErr := json.Marshal(map[string]any{"state": state, "error": err.Error()})
		return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusBadRequest}, marshalErr
	}
	return loadSourceJSON(http.StatusAccepted, state)
}

func (source loadRuntimeInterfaceSource) load(id string) (Manifest, *httpinterface.InterfaceResponse) {
	if source.server == nil || source.server.store == nil {
		response := httpinterface.InterfaceResponse{Payload: []byte(`{"error":"Load source unavailable"}`), Status: http.StatusServiceUnavailable}
		return Manifest{}, &response
	}
	if _, err := uuid.Parse(id); err != nil {
		response := loadSourceError(http.StatusBadRequest, "load id must be a UUID")
		return Manifest{}, &response
	}
	load, ok := source.server.store.GetRuntimeManifest(id)
	if !ok {
		response := loadSourceError(http.StatusNotFound, "Load not found")
		return Manifest{}, &response
	}
	return load, nil
}

var _ httpinterface.LoadRuntimeSource = loadRuntimeInterfaceSource{}
