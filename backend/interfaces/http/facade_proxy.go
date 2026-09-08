package httpinterface

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// FacadeCaller is the only capability required by an external Interface
// Package. The caller transports a named, versioned facade method and a public
// JSON payload; it does not expose the kernel store or a provider client.
type FacadeCaller func(context.Context, string, []byte) ([]byte, error)

type remoteFacade struct {
	interfaceID string
	call        FacadeCaller
}

// NewRemoteFacade creates the narrow Facade implementation used by a
// process-backed Interface Package. The returned value intentionally has no
// fallback handler or route set: all product behavior comes from typed
// projections returned by the host.
func NewRemoteFacade(interfaceID string, call FacadeCaller) Facade {
	return &remoteFacade{interfaceID: interfaceID, call: call}
}

func (f *remoteFacade) V1Handler() http.Handler     { return http.NotFoundHandler() }
func (f *remoteFacade) LegacyRoutes() []Route       { return nil }
func (f *remoteFacade) RegistryRoutes() []Route     { return nil }
func (f *remoteFacade) ControlPlaneRoutes() []Route { return nil }
func (f *remoteFacade) RuntimeRoutes() []Route      { return nil }
func (f *remoteFacade) StorageRoutes() []Route      { return nil }
func (f *remoteFacade) DisplayRoutes() []Route      { return nil }
func (f *remoteFacade) LinkRoutes() []Route         { return nil }

func (f *remoteFacade) invoke(ctx context.Context, method string, input any, output any) error {
	if f == nil || f.call == nil {
		return errors.New("Interface host facade is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	response, err := f.call(ctx, method, payload)
	if err != nil {
		return err
	}
	if output == nil || len(response) == 0 {
		return nil
	}
	if err := json.Unmarshal(response, output); err != nil {
		return err
	}
	return nil
}

type remoteLookup[T any] struct {
	Found bool `json:"found"`
	Value T    `json:"value"`
}

type remoteActionResult struct {
	Status int             `json:"status"`
	Value  json.RawMessage `json:"value"`
}

type remoteIDInput[T any] struct {
	ID    string `json:"id"`
	Input T      `json:"input,omitempty"`
}

func (f *remoteFacade) V1Composition() V1CompositionView {
	var value V1CompositionView
	_ = f.invoke(context.Background(), "v1.composition", nil, &value)
	return value
}

func (f *remoteFacade) V1Status() (V1Status, error) {
	var value V1Status
	err := f.invoke(context.Background(), "v1.status", nil, &value)
	return value, err
}

func (f *remoteFacade) V1Activity() ([]V1Activity, error) {
	var value []V1Activity
	err := f.invoke(context.Background(), "v1.activity", nil, &value)
	return value, err
}

func (f *remoteFacade) V1Capabilities() ([]V1Capability, error) {
	var value []V1Capability
	err := f.invoke(context.Background(), "v1.capabilities", nil, &value)
	return value, err
}

func (f *remoteFacade) V1CapabilityExplanation(id string) (V1CapabilityExplanation, bool, error) {
	var value remoteLookup[V1CapabilityExplanation]
	err := f.invoke(context.Background(), "v1.capability-explanation", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1Operation(id string) (V1Operation, bool, error) {
	var value remoteLookup[V1Operation]
	err := f.invoke(context.Background(), "v1.operation", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1Connections() ([]V1Connection, error) {
	var value []V1Connection
	err := f.invoke(context.Background(), "v1.connections", nil, &value)
	return value, err
}

func (f *remoteFacade) V1Connection(id string) (V1Connection, bool, error) {
	var value remoteLookup[V1Connection]
	err := f.invoke(context.Background(), "v1.connection", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1CreateConnection(input V1ConnectionInput) (V1Connection, error) {
	var value V1Connection
	err := f.invoke(context.Background(), "v1.create-connection", input, &value)
	return value, err
}

func (f *remoteFacade) V1UpdateConnection(id string, input V1ConnectionInput) (V1Connection, bool, error) {
	var value remoteLookup[V1Connection]
	err := f.invoke(context.Background(), "v1.update-connection", remoteIDInput[V1ConnectionInput]{ID: id, Input: input}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1ConnectionAction(input V1ActionInput) (V1PairingActionResult, error) {
	var value V1PairingActionResult
	err := f.invoke(context.Background(), "v1.connection-action", input, &value)
	return value, err
}

func (f *remoteFacade) V1Pockets(serviceID string) ([]V1Pocket, error) {
	var value []V1Pocket
	err := f.invoke(context.Background(), "v1.pockets", map[string]string{"serviceId": serviceID}, &value)
	return value, err
}

func (f *remoteFacade) V1Pocket(id string) (V1Pocket, bool, error) {
	var value remoteLookup[V1Pocket]
	err := f.invoke(context.Background(), "v1.pocket", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1CreatePocket(input V1PocketInput) (V1Pocket, error) {
	var value V1Pocket
	err := f.invoke(context.Background(), "v1.create-pocket", input, &value)
	return value, err
}

func (f *remoteFacade) V1UpdatePocket(id string, input V1PocketInput) (V1Pocket, bool, error) {
	var value remoteLookup[V1Pocket]
	err := f.invoke(context.Background(), "v1.update-pocket", remoteIDInput[V1PocketInput]{ID: id, Input: input}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1PocketAction(id string, input V1ActionInput) (V1Operation, error) {
	var value V1Operation
	err := f.invoke(context.Background(), "v1.pocket-action", remoteIDInput[V1ActionInput]{ID: id, Input: input}, &value)
	return value, err
}

func (f *remoteFacade) V1Loads() ([]V1Load, error) {
	var value []V1Load
	err := f.invoke(context.Background(), "v1.loads", nil, &value)
	return value, err
}

func (f *remoteFacade) V1Load(id string) (V1Load, bool, error) {
	var value remoteLookup[V1Load]
	err := f.invoke(context.Background(), "v1.load", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1LoadAction(id string, input V1ActionInput) (V1Operation, error) {
	var value V1Operation
	err := f.invoke(context.Background(), "v1.load-action", remoteIDInput[V1ActionInput]{ID: id, Input: input}, &value)
	return value, err
}

func (f *remoteFacade) V1WorkerHandoffs() ([]V1WorkerHandoff, error) {
	var value []V1WorkerHandoff
	err := f.invoke(context.Background(), "v1.worker-handoffs", nil, &value)
	return value, err
}

func (f *remoteFacade) V1WorkerHandoff(id string) (V1WorkerHandoff, bool, error) {
	var value remoteLookup[V1WorkerHandoff]
	err := f.invoke(context.Background(), "v1.worker-handoff", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1WorkerHandoffAction(ctx context.Context, id string, input V1ActionInput) (V1WorkerHandoff, error) {
	var value V1WorkerHandoff
	err := f.invoke(ctx, "v1.worker-handoff-action", remoteIDInput[V1ActionInput]{ID: id, Input: input}, &value)
	return value, err
}

func (f *remoteFacade) V1Computers() ([]V1ComputerMonitorEntry, error) {
	var value []V1ComputerMonitorEntry
	err := f.invoke(context.Background(), "v1.computers", nil, &value)
	return value, err
}

func (f *remoteFacade) V1Computer(id string) (V1ComputerDetail, bool, error) {
	var value remoteLookup[V1ComputerDetail]
	err := f.invoke(context.Background(), "v1.computer", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1ComputerAction(id string, input V1ActionInput) (V1Operation, error) {
	var value V1Operation
	err := f.invoke(context.Background(), "v1.computer-action", remoteIDInput[V1ActionInput]{ID: id, Input: input}, &value)
	return value, err
}

func (f *remoteFacade) V1Entity() (V1ProfileSetup, error) {
	var value V1ProfileSetup
	err := f.invoke(context.Background(), "v1.entity", nil, &value)
	return value, err
}

func (f *remoteFacade) V1EstablishEntity(ctx context.Context, input V1ProfileSetupInput) (V1ProfileSetup, error) {
	var value V1ProfileSetup
	err := f.invoke(ctx, "v1.establish-entity", input, &value)
	return value, err
}

func (f *remoteFacade) V1RecoverEntity(ctx context.Context, input V1EntityRecoveryInput) (V1ProfileSetup, error) {
	var value V1ProfileSetup
	err := f.invoke(ctx, "v1.recover-entity", input, &value)
	return value, err
}

func (f *remoteFacade) V1EntitySecurity() (V1EntitySecurityView, error) {
	var value V1EntitySecurityView
	err := f.invoke(context.Background(), "v1.entity-security", nil, &value)
	return value, err
}

func (f *remoteFacade) V1EntitySecurityAction(input V1EntitySecurityActionInput) (V1EntityActionResult, error) {
	return f.remoteEntityAction("v1.entity-security-action", input)
}

func (f *remoteFacade) V1EntityAuthenticationAction(input V1EntitySecurityActionInput) (V1EntityActionResult, error) {
	return f.remoteEntityAction("v1.entity-authentication-action", input)
}

func (f *remoteFacade) remoteEntityAction(method string, input V1EntitySecurityActionInput) (V1EntityActionResult, error) {
	var wire remoteActionResult
	if err := f.invoke(context.Background(), method, input, &wire); err != nil {
		return V1EntityActionResult{}, err
	}
	var value any
	if len(wire.Value) > 0 && string(wire.Value) != "null" {
		if err := json.Unmarshal(wire.Value, &value); err != nil {
			return V1EntityActionResult{}, err
		}
	}
	return V1EntityActionResult{Status: wire.Status, Value: value}, nil
}

func (f *remoteFacade) V1Permissions() ([]V1Permission, error) {
	var value []V1Permission
	err := f.invoke(context.Background(), "v1.permissions", nil, &value)
	return value, err
}

func (f *remoteFacade) V1Permission(id string) (V1Permission, bool, error) {
	var value remoteLookup[V1Permission]
	err := f.invoke(context.Background(), "v1.permission", map[string]string{"id": id}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1CreatePermission(input V1PermissionInput) (V1Permission, error) {
	var value V1Permission
	err := f.invoke(context.Background(), "v1.create-permission", input, &value)
	return value, err
}

func (f *remoteFacade) V1UpdatePermission(id string, input V1PermissionInput) (V1Permission, bool, error) {
	var value remoteLookup[V1Permission]
	err := f.invoke(context.Background(), "v1.update-permission", remoteIDInput[V1PermissionInput]{ID: id, Input: input}, &value)
	return value.Value, value.Found, err
}

func (f *remoteFacade) V1PermissionAction(id string, input V1ActionInput) (V1Operation, error) {
	var value V1Operation
	err := f.invoke(context.Background(), "v1.permission-action", remoteIDInput[V1ActionInput]{ID: id, Input: input}, &value)
	return value, err
}

var _ Facade = (*remoteFacade)(nil)
var _ V1CompositionSource = (*remoteFacade)(nil)
var _ V1StatusSource = (*remoteFacade)(nil)
var _ V1ActivitySource = (*remoteFacade)(nil)
var _ V1CapabilitySource = (*remoteFacade)(nil)
var _ V1OperationSource = (*remoteFacade)(nil)
var _ V1ConnectionSource = (*remoteFacade)(nil)
var _ V1ConnectionMutationSource = (*remoteFacade)(nil)
var _ V1ConnectionActionSource = (*remoteFacade)(nil)
var _ V1PocketSource = (*remoteFacade)(nil)
var _ V1PocketMutationSource = (*remoteFacade)(nil)
var _ V1PocketActionSource = (*remoteFacade)(nil)
var _ V1LoadSource = (*remoteFacade)(nil)
var _ V1LoadActionSource = (*remoteFacade)(nil)
var _ V1WorkerHandoffSource = (*remoteFacade)(nil)
var _ V1WorkerHandoffActionSource = (*remoteFacade)(nil)
var _ V1ComputerSource = (*remoteFacade)(nil)
var _ V1ComputerActionSource = (*remoteFacade)(nil)
var _ V1EntitySource = (*remoteFacade)(nil)
var _ V1EntitySecuritySource = (*remoteFacade)(nil)
var _ V1PermissionSource = (*remoteFacade)(nil)
var _ V1PermissionActionSource = (*remoteFacade)(nil)
