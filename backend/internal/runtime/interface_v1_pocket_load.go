package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Pockets exposes Pocket projections and delegates Pocket intent changes to
// the runtime store. The HTTP Interface Package receives only wire models.
func (f serverInterfaceFacade) V1Pockets(serviceID string) ([]httpinterface.V1Pocket, error) {
	values := f.server.store.ListPocketViews(strings.TrimSpace(serviceID))
	result := make([]httpinterface.V1Pocket, 0, len(values))
	for _, value := range values {
		health, err := f.server.pocketController.HealthForPocket(context.Background(), value.PocketID)
		if err != nil {
			return nil, err
		}
		projection, err := v1PocketFromRuntime(value, health)
		if err != nil {
			return nil, err
		}
		result = append(result, projection)
	}
	return result, nil
}

func (f serverInterfaceFacade) V1Pocket(id string) (httpinterface.V1Pocket, bool, error) {
	value, found := f.server.pocketViewWithRuntime(id)
	if !found {
		return httpinterface.V1Pocket{}, false, nil
	}
	health, err := f.server.pocketController.HealthForPocket(context.Background(), value.PocketID)
	if err != nil {
		return httpinterface.V1Pocket{}, false, err
	}
	projection, err := v1PocketFromRuntime(value, health)
	if err != nil {
		return httpinterface.V1Pocket{}, false, err
	}
	return projection, true, nil
}

func (f serverInterfaceFacade) V1CreatePocket(input httpinterface.V1PocketInput) (httpinterface.V1Pocket, error) {
	runtimeInput, err := v1PocketInputToRuntime(input)
	if err != nil {
		return httpinterface.V1Pocket{}, err
	}
	value, err := f.server.store.UpsertPocket(runtimeInput)
	if err != nil {
		return httpinterface.V1Pocket{}, err
	}
	f.server.recordPocketIntent(value)
	f.server.supervisor.WakeReconciler()
	view, found := f.server.pocketViewWithRuntime(value.PocketID)
	if !found {
		return httpinterface.V1Pocket{}, errors.New("created Pocket could not be read")
	}
	health, err := f.server.pocketController.HealthForPocket(context.Background(), view.PocketID)
	if err != nil {
		return httpinterface.V1Pocket{}, err
	}
	return v1PocketFromRuntime(view, health)
}

func (f serverInterfaceFacade) V1UpdatePocket(id string, input httpinterface.V1PocketInput) (httpinterface.V1Pocket, bool, error) {
	input.ID = id
	runtimeInput, err := v1PocketInputToRuntime(input)
	if err != nil {
		return httpinterface.V1Pocket{}, false, err
	}
	value, err := f.server.store.UpsertPocket(runtimeInput)
	if err != nil {
		return httpinterface.V1Pocket{}, false, err
	}
	f.server.recordPocketIntent(value)
	f.server.supervisor.WakeReconciler()
	view, found := f.server.pocketViewWithRuntime(id)
	if !found {
		return httpinterface.V1Pocket{}, false, nil
	}
	health, err := f.server.pocketController.HealthForPocket(context.Background(), view.PocketID)
	if err != nil {
		return httpinterface.V1Pocket{}, false, err
	}
	projection, err := v1PocketFromRuntime(view, health)
	if err != nil {
		return httpinterface.V1Pocket{}, false, err
	}
	return projection, true, nil
}

// V1PocketAction preserves the asynchronous lifecycle semantics while keeping
// HTTP decoding and operation projection in the Interface Package.
func (f serverInterfaceFacade) V1PocketAction(id string, input httpinterface.V1ActionInput) (httpinterface.V1Operation, error) {
	if input.Action != "start" && input.Action != "stop" {
		return httpinterface.V1Operation{}, errors.New("Pocket actions are start or stop")
	}
	view, found := f.server.pocketViewWithRuntime(id)
	if !found {
		return httpinterface.V1Operation{}, errors.New("pocket not found")
	}
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Operation{}, errors.New("xallet control plane is unavailable")
	}
	op, err := control.CreateOperation("pocket."+input.Action, "pocket:"+id)
	if err != nil {
		return httpinterface.V1Operation{}, err
	}
	desired := StatusRunning
	if input.Action == "stop" {
		desired = StatusStopped
	}
	go func() {
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "updating Pocket intent", nil)
		for _, load := range view.Loads {
			if manifest, found := f.server.store.GetRuntimeManifest(load.ID); found {
				_, _ = f.server.supervisor.SetDesired(manifest, desired)
			}
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "Pocket intent updated", map[string]any{"loadCount": len(view.Loads), "desiredStatus": desired})
	}()
	return v1OperationFromRuntime(op), nil
}

func (f serverInterfaceFacade) V1Loads() ([]httpinterface.V1Load, error) {
	values := make([]Load, 0)
	for _, pocket := range f.server.store.ListPocketViews("") {
		values = append(values, pocket.Loads...)
	}
	result := make([]httpinterface.V1Load, 0, len(values))
	for _, value := range values {
		projection, err := v1LoadFromRuntime(value)
		if err != nil {
			return nil, err
		}
		result = append(result, projection)
	}
	return result, nil
}

func (f serverInterfaceFacade) V1Load(id string) (httpinterface.V1Load, bool, error) {
	manifest, found := f.server.store.GetRuntimeManifest(id)
	if !found {
		return httpinterface.V1Load{}, false, nil
	}
	pocketID, item, _ := f.server.store.loadPocketContext(manifest.ID)
	state, _ := f.server.store.Get(manifest.ID)
	projection, err := v1LoadFromRuntime(newLoadView(pocketID, item, manifest, state))
	return projection, true, err
}

// V1LoadAction starts the existing supervised Load operation and returns its
// public accepted operation. Execution remains owned by the runtime Worker
// lifecycle and selected Manager/Builder Packages.
func (f serverInterfaceFacade) V1LoadAction(id string, input httpinterface.V1ActionInput) (httpinterface.V1Operation, error) {
	manifest, found := f.server.store.GetRuntimeManifest(id)
	if !found {
		return httpinterface.V1Operation{}, errors.New("load not found")
	}
	if input.Action != "start" && input.Action != "stop" && input.Action != "restart" && input.Action != "scale" && input.Action != "failover" {
		return httpinterface.V1Operation{}, errors.New("unsupported Load action")
	}
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Operation{}, errors.New("xallet control plane is unavailable")
	}
	op, err := control.CreateOperation("load."+input.Action, "load:"+manifest.ID)
	if err != nil {
		return httpinterface.V1Operation{}, err
	}
	go f.server.runV1LoadOperation(op.ID, httpinterface.V1ActionInput{Action: input.Action, Input: input.Input}, manifest)
	return v1OperationFromRuntime(op), nil
}

func v1PocketInputToRuntime(input httpinterface.V1PocketInput) (PocketInput, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return PocketInput{}, err
	}
	var value PocketInput
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return PocketInput{}, err
	}
	return value, nil
}

func v1PocketFromRuntime(value PocketView, health PocketHealthView) (httpinterface.V1Pocket, error) {
	composition, err := marshalOptionalJSON(value.Composition)
	if err != nil {
		return httpinterface.V1Pocket{}, err
	}
	items := make([]json.RawMessage, 0, len(value.Items))
	for _, item := range value.Items {
		itemBody, err := marshalV1ProductJSON(item)
		if err != nil {
			return httpinterface.V1Pocket{}, err
		}
		items = append(items, json.RawMessage(itemBody))
	}
	loads := make([]httpinterface.V1Load, 0, len(value.Loads))
	for _, load := range value.Loads {
		projection, err := v1LoadFromRuntime(load)
		if err != nil {
			return httpinterface.V1Pocket{}, err
		}
		loads = append(loads, projection)
	}
	return httpinterface.V1Pocket{
		PocketID: value.PocketID, Name: value.Name,
		Composition: composition, Items: items, Status: value.Status,
		DesiredStatus: value.DesiredStatus, Message: value.Message,
		Health: httpinterface.V1PocketHealth{
			PocketID: health.PocketID, Status: string(health.Status),
			DesiredItems: health.DesiredItems, ReadyItems: health.ReadyItems,
			DegradedItems: health.DegradedItems, FailedItems: health.FailedItems,
			Message: health.Message, ObservedAt: health.ObservedAt,
		},
		Loads: loads,
	}, nil
}

func v1LoadFromRuntime(value Load) (httpinterface.V1Load, error) {
	spec, err := marshalV1ProductJSON(value.Spec)
	if err != nil {
		return httpinterface.V1Load{}, err
	}
	observation, err := marshalV1ProductJSON(value.Observation)
	if err != nil {
		return httpinterface.V1Load{}, err
	}
	return httpinterface.V1Load{
		LoadID: value.LoadID, ID: value.ID, ContainerID: value.ContainerID, PocketID: value.PocketID,
		ItemID: value.ItemID, Kind: canonicalProductPocketItemKind(value.Kind), ServiceID: value.ServiceID,
		Replica: value.Replica, EngineID: string(value.EngineID), EngineNativeID: value.EngineNativeID,
		NativeID: value.NativeID, Endpoint: value.Endpoint, Status: string(value.Status), LastError: value.LastError,
		Health: value.Health, Healthy: value.Healthy, ObservedAt: value.ObservedAt, CreatedAt: value.CreatedAt,
		UpdatedAt: value.UpdatedAt, Spec: spec, Observation: observation,
	}, nil
}

func marshalV1ProductJSON(value any) (json.RawMessage, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var product any
	if err := json.Unmarshal(body, &product); err != nil {
		return nil, err
	}
	normalizeV1ProductJSON(product)
	body, err = json.Marshal(product)
	return json.RawMessage(body), err
}

func normalizeV1ProductJSON(value any) {
	switch typed := value.(type) {
	case map[string]any:
		delete(typed, "applicationId")
		if kind, ok := typed["kind"].(string); ok && kind == "layer" {
			typed["kind"] = string(PocketItemWorker)
		}
		for _, child := range typed {
			normalizeV1ProductJSON(child)
		}
	case []any:
		for _, child := range typed {
			normalizeV1ProductJSON(child)
		}
	}
}

func canonicalProductPocketItemKind(kind PocketItemKind) string {
	if kind == "layer" {
		return string(PocketItemWorker)
	}
	return string(kind)
}

func marshalOptionalJSON(value any) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	body, err := json.Marshal(value)
	return json.RawMessage(body), err
}
