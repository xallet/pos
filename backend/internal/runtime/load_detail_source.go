package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	"github.com/google/uuid"
)

type loadDetailInterfaceSource struct{ server *Server }

func (source loadDetailInterfaceSource) GetLoad(_ context.Context, request httpinterface.LoadDetailRequest) (httpinterface.InterfaceResponse, error) {
	return source.loadView(request.ID)
}

func (source loadDetailInterfaceSource) GetLoadByServiceID(_ context.Context, request httpinterface.LoadDetailRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load source unavailable")
	}
	load, ok := source.server.store.GetRuntimeManifestByServiceID(request.ID)
	if !ok {
		return loadSourceError(http.StatusNotFound, "Load not found"), nil
	}
	return source.loadViewForManifest(load, "/api/loads/"+load.ID)
}

func (source loadDetailInterfaceSource) ExecuteLoadDetail(ctx context.Context, request httpinterface.LoadDetailRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load source unavailable")
	}
	load, ok := source.server.store.GetRuntimeManifest(request.ID)
	if !ok {
		return loadSourceError(http.StatusNotFound, "Load not found"), nil
	}
	switch request.Action {
	case "status":
		state, _ := source.server.store.Get(load.ID)
		return loadSourceJSON(http.StatusOK, state)
	case "start", "stop", "restart":
		operationCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		var state State
		var err error
		switch request.Action {
		case "start":
			state, err = source.server.supervisor.Start(operationCtx, load)
		case "stop":
			state, err = source.server.supervisor.Stop(operationCtx, load)
		case "restart":
			state, err = source.server.supervisor.Restart(operationCtx, load)
		}
		if err != nil {
			payload, marshalErr := json.Marshal(map[string]any{"state": state, "error": err.Error()})
			return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusBadGateway}, marshalErr
		}
		return loadSourceJSON(http.StatusOK, state)
	default:
		return loadSourceError(http.StatusNotFound, "Load operation not found"), nil
	}
}

func (source loadDetailInterfaceSource) loadView(id string) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load source unavailable")
	}
	if _, err := uuid.Parse(id); err != nil {
		return loadSourceError(http.StatusBadRequest, "load id must be a UUID"), nil
	}
	load, ok := source.server.store.GetRuntimeManifest(id)
	if !ok {
		return loadSourceError(http.StatusNotFound, "Load not found"), nil
	}
	return source.loadViewForManifest(load, "/api/loads/"+load.ID)
}

func (source loadDetailInterfaceSource) loadViewForManifest(load Manifest, location string) (httpinterface.InterfaceResponse, error) {
	state, _ := source.server.store.Get(load.ID)
	pocketID, item, _ := source.server.store.loadPocketContext(load.ID)
	payload, err := json.Marshal(newLoadView(pocketID, item, load, state))
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK, Headers: map[string]string{"Content-Location": location}}, err
}

func loadSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

var _ httpinterface.LoadDetailSource = loadDetailInterfaceSource{}
