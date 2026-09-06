package runtime

import (
	"context"
	"encoding/json"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type loadPlacementInterfaceSource struct{ server *Server }

func (source loadPlacementInterfaceSource) GetLoadPlacement(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	value, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, value)
}

func (source loadPlacementInterfaceSource) GetPlacementCandidates(_ context.Context, request httpinterface.LoadPlacementReadRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	driver, err := source.server.supervisor.driverFor(load)
	if err != nil || !placementDriverSupported(driver) {
		return loadPlacementSourceError(http.StatusUnprocessableEntity, "load does not have a placeable execution Package"), nil
	}
	assessment, err := control.AssessLoadPlacement(load, driver, LoadPlacementInput{PreferredNodeID: request.PreferredNodeID})
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, assessment)
}

func (source loadPlacementInterfaceSource) GetLoadObservations(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	values, err := control.ListLoadObservations(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, map[string]any{"observations": values})
}

func (source loadPlacementInterfaceSource) GetFailoverAssessment(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	assessment, err := control.AssessLoadFailover(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, assessment)
}

func (source loadPlacementInterfaceSource) GetLoadReplicaSet(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	value, err := control.GetLoadReplicaSet(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, value)
}

func (source loadPlacementInterfaceSource) load(id string) (Manifest, *httpinterface.InterfaceResponse) {
	load, response := (loadRuntimeInterfaceSource{server: source.server}).load(id)
	return load, response
}

func loadPlacementSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func loadPlacementSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LoadPlacementReadSource = loadPlacementInterfaceSource{}
