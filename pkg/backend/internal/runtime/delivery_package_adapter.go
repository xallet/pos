package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	packageprotocol "github.com/xallet/xallet/protocol"
	deliveryprotocol "github.com/xallet/xallet/protocol/delivery"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/networktarget"
)

const httpDeliveryWorkerPackageID = "xallet.io/http-delivery"

// ErrEventDeliveryPackageUnavailable is returned when an explicit composition
// does not provide an outbound HTTP event-consumer Worker.
var ErrEventDeliveryPackageUnavailable = errors.New("HTTP delivery Worker Package is not provided by the active composition")

// EventDeliveryExecutor is the narrow boundary between kernel-owned delivery
// policy and the selected Package that performs the network request.
type EventDeliveryExecutor interface {
	DeliverEvent(context.Context, deliveryprotocol.Request) (deliveryprotocol.Response, error)
}

type packageEventDeliveryExecutor struct{ supervisor *Supervisor }

// EventDeliveryExecutor returns a stable adapter whose Package selection is
// read at invocation time, so a composition change takes effect without
// replacing the control plane's delivery worker.
func (s *Supervisor) EventDeliveryExecutor() EventDeliveryExecutor {
	if s == nil {
		return nil
	}
	return packageEventDeliveryExecutor{supervisor: s}
}

func (executor packageEventDeliveryExecutor) DeliverEvent(ctx context.Context, input deliveryprotocol.Request) (deliveryprotocol.Response, error) {
	if err := input.Validate(); err != nil {
		return deliveryprotocol.Response{}, err
	}
	if executor.supervisor == nil {
		return deliveryprotocol.Response{}, ErrEventDeliveryPackageUnavailable
	}
	if executor.supervisor.store == nil {
		return deliveryprotocol.Response{}, ErrEventDeliveryPackageUnavailable
	}
	invoker, packageID := executor.supervisor.eventDeliveryPackageSnapshot()
	if invoker == nil || strings.TrimSpace(packageID) == "" {
		return deliveryprotocol.Response{}, ErrEventDeliveryPackageUnavailable
	}
	identity, err := executor.supervisor.store.LocalIdentity()
	if err != nil {
		return deliveryprotocol.Response{}, fmt.Errorf("load local delivery identity: %w", err)
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return deliveryprotocol.Response{}, fmt.Errorf("encode HTTP delivery request: %w", err)
	}
	workerID := "worker:delivery:" + input.DeliveryID
	load := Manifest{ID: "delivery:" + input.DeliveryID, ItemID: input.DeliveryID, WorkerID: workerID, ServiceID: packageID}
	invocation := PluginInvocation{
		Operation: pluginprotocol.OperationEventConsume, RequestID: input.RequestID,
		Kind: pluginprotocol.KindWorker, PackageID: packageID, NodeID: identity.NodeID,
		WorkerID: workerID, Load: load, Driver: &Driver{Component: "http-delivery"},
		CapabilityContext: []string{"event.delivery.http", string(hostprotocol.CapabilityNetworkConnect)}, Intent: payload,
	}
	invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleWorker)
	if err != nil {
		return deliveryprotocol.Response{}, fmt.Errorf("admit HTTP delivery Worker: %w", err)
	}
	destination, err := networktarget.ConnectIntent(input.Endpoint)
	if err != nil {
		return deliveryprotocol.Response{}, fmt.Errorf("resolve HTTP delivery destination: %w", err)
	}
	invocation, err = executor.supervisor.enforceInvocationHostCapability(ctx, invocation, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &destination
	})
	if err != nil {
		return deliveryprotocol.Response{}, err
	}
	result, err := invoker.Invoke(ctx, invocation)
	if err != nil {
		return deliveryprotocol.Response{}, fmt.Errorf("invoke HTTP delivery Worker: %w", err)
	}
	var response deliveryprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return deliveryprotocol.Response{}, fmt.Errorf("decode HTTP delivery Worker response: %w", err)
	}
	if err := response.Validate(input); err != nil {
		return deliveryprotocol.Response{}, fmt.Errorf("validate HTTP delivery Worker response: %w", err)
	}
	return response, nil
}

func (s *Supervisor) eventDeliveryPackageSnapshot() (PluginInvoker, string) {
	if s == nil {
		return nil, ""
	}
	s.deliveryPackageMu.RLock()
	defer s.deliveryPackageMu.RUnlock()
	return s.eventDeliveryPackage, s.eventDeliveryPackageID
}
