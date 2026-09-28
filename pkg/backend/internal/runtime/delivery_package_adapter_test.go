package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	deliveryprotocol "github.com/xallet/xallet/protocol/delivery"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
)

type recordingHTTPDeliveryPackage struct {
	invocations []PluginInvocation
}

func (p *recordingHTTPDeliveryPackage) ID() string { return httpDeliveryWorkerPackageID }

func (p *recordingHTTPDeliveryPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"worker"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceEventConsumer},
		Capabilities: []string{pluginprotocol.CapabilityEventConsume, pluginprotocol.CapabilityHealth},
		Provides:     []string{"event.delivery.http"},
		Requires: []pluginprotocol.Requirement{{
			PackageID: hostBrokerPackageID, Capability: string(hostprotocol.CapabilityNetworkConnect), Role: "organizer",
		}},
		Permissions: []string{"network:connect"},
	}
}

func (p *recordingHTTPDeliveryPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingHTTPDeliveryPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingHTTPDeliveryPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var input deliveryprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &input); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(deliveryprotocol.NewResponse(input, true, http.StatusNoContent, false, "delivery accepted"))
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Status: "delivered", Message: "delivery accepted", Payload: payload}, nil
}

func httpDeliveryWorkerManifest(pkg *recordingHTTPDeliveryPackage) PluginManifest {
	return PluginManifest{
		ID: pkg.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceEventConsumer},
		Capabilities: []string{pluginprotocol.CapabilityEventConsume, pluginprotocol.CapabilityHealth},
		Provides:     []string{"event.delivery.http"},
		Requires: []PackageRequirement{{
			PackageID: hostBrokerPackageID, Capability: string(hostprotocol.CapabilityNetworkConnect), Role: PackageRoleOrganizer,
		}},
		Permissions: []string{"network:connect"},
	}
}

func hostBrokerManifest(pkg *recordingHostBrokerPackage) PluginManifest {
	return PluginManifest{
		ID: pkg.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityHealth},
		Provides: []string{
			"host.capability.enforce", string(hostprotocol.CapabilityNetworkConnect),
		},
	}
}

func TestEventDeliveryUsesSelectedWorkerAndHostBroker(t *testing.T) {
	store, control := newRoutingTestStore(t)
	delivery := queuedPackageDelivery(t, store, control)
	worker := &recordingHTTPDeliveryPackage{}
	broker := &recordingHostBrokerPackage{allowed: true}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetPlugin(worker)
	supervisor.SetPlugin(broker)
	manifests := []PluginManifest{httpDeliveryWorkerManifest(worker), hostBrokerManifest(broker)}
	for _, manifest := range manifests {
		supervisor.activePluginManifests[manifest.ID] = manifest
	}
	supervisor.configureEventDeliveryWorkerPackagesLocked(manifests)

	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{Configured: true, ID: "delivery-test"}, manifests)
	control.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("explicit composition used the direct HTTP delivery fallback")
		return nil, errors.New("direct fallback invoked")
	})

	if worked, err := control.deliverNext(t.Context()); err != nil || !worked {
		t.Fatalf("selected Package delivery failed: worked=%v err=%v", worked, err)
	}
	if len(worker.invocations) != 1 {
		t.Fatalf("expected one event-consumer Worker invocation, got %+v", worker.invocations)
	}
	invocation := worker.invocations[0]
	if invocation.Operation != pluginprotocol.OperationEventConsume || invocation.Kind != pluginprotocol.KindWorker {
		t.Fatalf("unexpected event-consumer invocation: %+v", invocation)
	}
	if invocation.Authorization == nil || !invocation.Authorization.AllowsCapability(string(hostprotocol.CapabilityNetworkConnect)) {
		t.Fatalf("delivery Worker did not receive network capability scope: %+v", invocation.Authorization)
	}
	if len(invocation.HostDecisions) != 1 || invocation.HostDecisions[0].Permit == nil {
		t.Fatalf("delivery Worker did not receive an exact Host permit: %+v", invocation.HostDecisions)
	}
	if len(broker.requests) != 1 || broker.requests[0].Network == nil || broker.requests[0].Network.Host != "target.example" || broker.requests[0].Network.Port != 443 {
		t.Fatalf("Host broker did not receive the exact delivery destination: %+v", broker.requests)
	}
	updated, err := control.GetDelivery(delivery.ID)
	if err != nil || updated.Status != DeliveryDelivered || updated.LastStatusCode != http.StatusNoContent {
		t.Fatalf("unexpected selected Package delivery state: delivery=%+v err=%v", updated, err)
	}
}

func TestExplicitCompositionFailsClosedWithoutHTTPDeliveryWorker(t *testing.T) {
	store, control := newRoutingTestStore(t)
	delivery := queuedPackageDelivery(t, store, control)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{Configured: true, ID: "kernel-only"}, nil)
	control.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("a composition without the HTTP Delivery Worker used direct networking")
		return nil, errors.New("direct fallback invoked")
	})

	if worked, err := control.deliverNext(t.Context()); err != nil || !worked {
		t.Fatalf("fail-closed delivery did not complete its state transition: worked=%v err=%v", worked, err)
	}
	updated, err := control.GetDelivery(delivery.ID)
	if err != nil || updated.Status != DeliveryFailed || updated.LastError != ErrEventDeliveryPackageUnavailable.Error() {
		t.Fatalf("missing HTTP Delivery Worker was not reported safely: delivery=%+v err=%v", updated, err)
	}
}

func TestExecutableHTTPDeliveryWorkerUsesPersistentIPC(t *testing.T) {
	binary := executablePackageForTest(t, "xallet-package-http-delivery")
	brokerBinary := executablePackageForTest(t, "xallet-package-host-broker")
	root := packageIPCWorkspaceForTest(t)
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	workerManifest := httpDeliveryWorkerManifest(&recordingHTTPDeliveryPackage{})
	workerManifest.Executable, workerManifest.Transport = binary, "ipc"
	brokerManifest := hostBrokerManifest(&recordingHostBrokerPackage{})
	brokerManifest.Executable, brokerManifest.Transport = brokerBinary, "ipc"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{workerManifest, brokerManifest}); err != nil {
		t.Fatalf("start HTTP Delivery Worker: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop HTTP Delivery Worker: %v", err)
		}
	})

	// The sandbox deliberately does not permit a test listener. A closed local
	// port still exercises the selected Worker, Host Broker permit, persistent
	// IPC request, and typed failure response without reaching an external host.
	input := deliveryprotocol.NewSendRequest("delivery-ipc-1", "http://127.0.0.1:1/deliver", "delivery-ipc-1", "entity-1", "node-1", "signature", "idempotency-ipc-1", json.RawMessage(`{"event":"safe"}`))
	response, err := supervisor.EventDeliveryExecutor().DeliverEvent(ctx, input)
	if err != nil || response.Accepted || !response.Retryable || response.StatusCode != 0 || response.Message != "delivery target is unavailable" {
		t.Fatalf("executable HTTP Delivery Worker did not return the typed IPC result: response=%+v err=%v lifecycle=%+v", response, err, supervisor.PluginLifecycleStates())
	}
	endpoint, err := packageIPCEndpoint(root, httpDeliveryWorkerPackageID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(endpoint); err != nil {
		t.Fatalf("HTTP Delivery Worker IPC endpoint was not created: %v", err)
	}
}

func queuedPackageDelivery(t *testing.T, store *Store, control *ControlPlane) Delivery {
	t.Helper()
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada"}); err != nil {
		t.Fatal(err)
	}
	account, err := control.UpsertAccount(AccountLinkInput{AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct-1", Label: "Personal", Status: AccountActive})
	if err != nil {
		t.Fatal(err)
	}
	node, err := store.UpsertNode(NodeRecordInput{
		NodeID: "node-target", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "test", Capabilities: []string{"message.receive"}, TrustLevel: NodeTrustTrusted,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpsertEndpoint(node.NodeID, NodeEndpointInput{Capability: "message.receive", URL: "https://target.example/deliver"}); err != nil {
		t.Fatal(err)
	}
	grant, err := control.UpsertGrant(GrantInput{Name: "Automatic message", AccountLinkID: account.ID, EventTypes: []string{"message"}, AllowedFields: []string{"text"}, Approval: ApprovalAutomatic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpsertRoute(RouteInput{Name: "Deliver message", AccountLinkID: account.ID, EventType: "message", GrantID: grant.ID, TargetCapability: "message.receive"}); err != nil {
		t.Fatal(err)
	}
	event := store.IngestEvent(ChannelEventInput{ID: "event-1", AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct-1", EventType: "message", Text: "hello"})
	if err = control.RouteEvent(event); err != nil {
		t.Fatal(err)
	}
	deliveries, err := control.ListDeliveries()
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("expected one queued delivery: deliveries=%+v err=%v", deliveries, err)
	}
	return deliveries[0]
}
