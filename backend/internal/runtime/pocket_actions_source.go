package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type pocketActionInterfaceSource struct{ server *Server }

func (source pocketActionInterfaceSource) ExecutePocketAction(ctx context.Context, request httpinterface.PocketActionRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket action source unavailable")
	}
	if load, ok := source.server.store.GetRuntimeManifest(request.ID); ok {
		return source.executeLoadBackedAction(ctx, load, request)
	}
	view, ok := source.server.store.GetPocketView(request.ID)
	if !ok {
		return pocketActionSourceError(http.StatusNotFound, "Pocket not found"), nil
	}
	if view.ApplicationID == "" {
		return pocketActionSourceError(http.StatusConflict, "Pocket action requires a managed singleton Pocket"), nil
	}
	return source.executeLegacyPocketAction(ctx, view, request)
}

func (source pocketActionInterfaceSource) executeLoadBackedAction(ctx context.Context, load Manifest, request httpinterface.PocketActionRequest) (httpinterface.InterfaceResponse, error) {
	switch request.Action {
	case "status", "start", "stop", "restart":
		return (loadDetailInterfaceSource{server: source.server}).ExecuteLoadDetail(ctx, httpinterface.LoadDetailRequest{ID: load.ID, Action: request.Action})
	case "logs":
		return (loadRuntimeInterfaceSource{server: source.server}).GetLoadLogs(ctx, load.ID)
	case "desired":
		return (loadRuntimeInterfaceSource{server: source.server}).SetLoadDesired(ctx, httpinterface.LoadDesiredRequest{ID: load.ID, Body: request.Body})
	default:
		return pocketActionSourceError(http.StatusNotFound, "Pocket action not found"), nil
	}
}

func (source pocketActionInterfaceSource) executeLegacyPocketAction(ctx context.Context, view PocketView, request httpinterface.PocketActionRequest) (httpinterface.InterfaceResponse, error) {
	switch request.Action {
	case "status":
		return pocketActionSourceJSON(http.StatusOK, view)
	case "desired":
		decoder := json.NewDecoder(bytes.NewReader(request.Body))
		decoder.DisallowUnknownFields()
		var input struct {
			Status PocketStatus `json:"status"`
		}
		if err := decoder.Decode(&input); err != nil {
			return pocketActionSourceError(http.StatusBadRequest, "invalid desired-state payload"), nil
		}
		if _, err := source.server.store.SetPocketDesired(view.ApplicationID, input.Status); err != nil {
			return pocketActionSourceError(http.StatusBadRequest, err.Error()), nil
		}
		source.server.supervisor.WakeReconciler()
		updated, _ := source.server.pocketViewWithRuntime(view.PocketID)
		return pocketActionSourceJSON(http.StatusAccepted, updated)
	case "start", "stop", "restart":
		operationCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		var err error
		switch request.Action {
		case "start":
			_, err = source.server.store.SetPocketDesired(view.ApplicationID, PocketRunning)
			if err == nil {
				err = source.server.supervisor.ReconcilePocket(operationCtx, view.PocketID)
			}
		case "stop":
			_, err = source.server.store.SetPocketDesired(view.ApplicationID, PocketStopped)
			if err == nil {
				err = source.server.supervisor.ReconcilePocket(operationCtx, view.PocketID)
			}
		case "restart":
			_, err = source.server.store.SetPocketDesired(view.ApplicationID, PocketStopped)
			if err == nil {
				err = source.server.supervisor.ReconcilePocket(operationCtx, view.PocketID)
			}
			if err == nil {
				_, err = source.server.store.SetPocketDesired(view.ApplicationID, PocketRunning)
			}
			if err == nil {
				err = source.server.supervisor.ReconcilePocket(operationCtx, view.PocketID)
			}
		}
		if err != nil {
			return pocketActionSourceError(http.StatusBadGateway, err.Error()), nil
		}
		updated, _ := source.server.pocketViewWithRuntime(view.PocketID)
		return pocketActionSourceJSON(http.StatusOK, updated)
	default:
		return pocketActionSourceError(http.StatusNotFound, "Pocket action not found"), nil
	}
}

func pocketActionSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func pocketActionSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.PocketActionSource = pocketActionInterfaceSource{}
