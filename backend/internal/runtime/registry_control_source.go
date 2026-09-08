package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type registryControlSource struct{ server *Server }

func (source registryControlSource) RegistryComposition(ctx context.Context, method string, body json.RawMessage) (httpinterface.RegistryControlResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.RegistryControlResponse{}, errors.New("xallet control plane is unavailable")
	}
	if method == http.MethodGet {
		source.server.compositionMu.RLock()
		composition := cloneRuntimeComposition(source.server.composition)
		active := make([]PluginManifest, len(source.server.activePluginEntries))
		copy(active, source.server.activePluginEntries)
		source.server.compositionMu.RUnlock()
		payload, err := json.Marshal(map[string]any{
			"schema":             "xallet.runtime.composition.v1",
			"composition":        composition,
			"activePackages":     active,
			"platformExtensions": source.server.ExtensionStatuses(),
		})
		return httpinterface.RegistryControlResponse{Payload: payload, Status: http.StatusOK}, err
	}
	if method != http.MethodPut {
		return httpinterface.RegistryControlResponse{Status: http.StatusMethodNotAllowed}, nil
	}
	var mutation RuntimeCompositionMutation
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&mutation); err != nil {
		return registryControlError(http.StatusBadRequest, "invalid composition request: "+err.Error()), nil
	}
	mutation.Composition.Configured = true
	if err := validateRuntimeComposition(mutation.Composition); err != nil || strings.TrimSpace(mutation.Composition.ID) == "" {
		if err == nil {
			err = errors.New("runtime composition id is required")
		}
		return registryControlError(http.StatusBadRequest, err.Error()), nil
	}
	control := source.server.store.ControlPlane()
	if control == nil {
		return registryControlError(http.StatusServiceUnavailable, "xallet control plane is unavailable"), nil
	}
	op, err := control.CreateOperation("composition.apply", "composition:"+mutation.Composition.ID)
	if err != nil {
		return httpinterface.RegistryControlResponse{}, err
	}
	_, _ = control.UpdateOperation(op.ID, OperationRunning, "applying Package composition", nil)
	accepted, active, applyErr := source.server.ApplyRuntimeComposition(ctx, mutation)
	if applyErr != nil {
		_, _ = control.UpdateOperation(op.ID, OperationFailed, applyErr.Error(), nil)
		status := http.StatusUnprocessableEntity
		if errors.Is(applyErr, ErrRuntimeCompositionConflict) {
			status = http.StatusConflict
		}
		return registryControlError(status, applyErr.Error()), nil
	}
	result := map[string]any{"composition": accepted, "activePackages": active}
	completed, _ := control.UpdateOperation(op.ID, OperationCompleted, "Package composition applied", result)
	if entity, entityErr := control.GetEntity(); entityErr == nil {
		control.audit(entity.ID, "RUNTIME_COMPOSITION_UPDATED", "composition:"+accepted.ID, map[string]any{"revision": accepted.Revision})
	}
	payload, err := json.Marshal(map[string]any{"operation": completed, "composition": accepted, "activePackages": active})
	return httpinterface.RegistryControlResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source registryControlSource) RegistryObservationGrants(_ context.Context, method string, body json.RawMessage) (httpinterface.RegistryControlResponse, error) {
	if source.server == nil || source.server.store == nil || source.server.store.ControlPlane() == nil {
		return registryControlError(http.StatusServiceUnavailable, "xallet control plane is unavailable"), nil
	}
	control := source.server.store.ControlPlane()
	if method == http.MethodGet {
		grants, err := control.ListObservationGrants()
		if err != nil {
			return registryControlError(http.StatusInternalServerError, err.Error()), nil
		}
		payload, err := json.Marshal(grants)
		return httpinterface.RegistryControlResponse{Payload: payload, Status: http.StatusOK}, err
	}
	if method != http.MethodPut {
		return httpinterface.RegistryControlResponse{Status: http.StatusMethodNotAllowed}, nil
	}
	var input ObservationGrantInput
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return registryControlError(http.StatusBadRequest, "invalid observation grant request: "+err.Error()), nil
	}
	if strings.TrimSpace(input.PackageID) == "" {
		return registryControlError(http.StatusBadRequest, "packageId is required"), nil
	}
	op, err := control.CreateOperation("observation.grant", "package:"+strings.TrimSpace(input.PackageID))
	if err != nil {
		return httpinterface.RegistryControlResponse{}, err
	}
	_, _ = control.UpdateOperation(op.ID, OperationRunning, "updating Package observation grant", nil)
	grant, err := control.UpsertObservationGrant(input)
	if err != nil {
		_, _ = control.UpdateOperation(op.ID, OperationFailed, err.Error(), nil)
		return registryControlError(http.StatusBadRequest, err.Error()), nil
	}
	source.server.supervisor.WakeReconciler()
	completed, _ := control.UpdateOperation(op.ID, OperationCompleted, "Package observation grant updated", map[string]any{"grant": grant})
	payload, err := json.Marshal(map[string]any{"operation": completed, "grant": grant})
	return httpinterface.RegistryControlResponse{Payload: payload, Status: http.StatusOK}, err
}

func registryControlError(status int, message string) httpinterface.RegistryControlResponse {
	payload, _ := json.Marshal(map[string]any{"error": message})
	return httpinterface.RegistryControlResponse{Payload: payload, Status: status}
}

var _ httpinterface.RegistryControlSource = registryControlSource{}
