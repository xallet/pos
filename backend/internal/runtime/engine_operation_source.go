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

type engineOperationInterfaceSource struct{ server *Server }

func (source engineOperationInterfaceSource) ExecuteEngineOperation(ctx context.Context, request httpinterface.EngineOperationRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.containerEngines == nil {
		return httpinterface.InterfaceResponse{}, errors.New("engine operation source unavailable")
	}
	engineID := EngineID(request.EngineID)
	engine, ok := source.server.containerEngines.Get(engineID)
	if !ok {
		return engineOperationSourceError(http.StatusNotFound, "container engine not found"), nil
	}
	switch request.Operation {
	case "login":
		if request.Method != http.MethodPost {
			return engineOperationSourceError(http.StatusMethodNotAllowed, "method not allowed"), nil
		}
		var input struct {
			Registry string `json:"registry"`
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := decodeEngineOperationPayload(request.Body, &input); err != nil {
			return engineOperationSourceError(http.StatusBadRequest, "invalid registry credentials"), nil
		}
		authenticator, ok := engine.(ContainerRegistryAuthenticator)
		if !ok {
			return engineOperationSourceError(http.StatusNotImplemented, "engine does not support registry authentication"), nil
		}
		if err := authenticator.Login(ctx, input.Registry, input.Username, input.Password); err != nil {
			return engineOperationSourceError(http.StatusBadGateway, err.Error()), nil
		}
		return engineOperationSourceJSON(http.StatusOK, map[string]any{"engineId": engineID, "registry": input.Registry, "authenticated": true})
	case "events":
		if request.Method != http.MethodGet {
			return engineOperationSourceError(http.StatusMethodNotAllowed, "method not allowed"), nil
		}
		operator, ok := engine.(ContainerOperator)
		if !ok {
			return engineOperationSourceError(http.StatusNotImplemented, "engine does not support events"), nil
		}
		until := request.Until
		if until == "" {
			until = time.Now().UTC().Format(time.RFC3339Nano)
		}
		output, err := operator.Events(ctx, request.Since, until)
		if err != nil {
			return engineOperationSourceError(http.StatusBadGateway, err.Error()), nil
		}
		return engineOperationSourceJSON(http.StatusOK, map[string]any{"engineId": engineID, "events": output})
	case "prune-images", "prune-volumes":
		if request.Method != http.MethodPost {
			return engineOperationSourceError(http.StatusMethodNotAllowed, "method not allowed"), nil
		}
		var input struct {
			Confirm bool `json:"confirm"`
		}
		if err := decodeEngineOperationPayload(request.Body, &input); err != nil || !input.Confirm {
			return engineOperationSourceError(http.StatusBadRequest, "prune requires {\"confirm\":true}"), nil
		}
		operator, ok := engine.(ContainerOperator)
		if !ok {
			return engineOperationSourceError(http.StatusNotImplemented, "engine does not support pruning"), nil
		}
		var output string
		var err error
		if request.Operation == "prune-images" {
			output, err = operator.PruneImages(ctx)
		} else {
			output, err = operator.PruneVolumes(ctx)
		}
		if err != nil {
			return engineOperationSourceError(http.StatusBadGateway, err.Error()), nil
		}
		return engineOperationSourceJSON(http.StatusOK, map[string]any{"engineId": engineID, "output": output})
	default:
		return engineOperationSourceError(http.StatusNotFound, "engine operation not found"), nil
	}
}

func decodeEngineOperationPayload(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func engineOperationSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func engineOperationSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.EngineOperationSource = engineOperationInterfaceSource{}
