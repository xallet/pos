package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"time"

	gateprotocol "github.com/xallet/xallet/protocol/gateway"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
)

type recordingApplicationGatewayPackage struct {
	invocations []PluginInvocation
}

func (p *recordingApplicationGatewayPackage) ID() string { return "xallet.io/application-gateway" }

func (p *recordingApplicationGatewayPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceAction, pluginprotocol.SurfaceReconciliation, pluginprotocol.SurfaceObservation,
		},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{applicationGatewayPackageCapability},
		Permissions:  []string{"network:listen", "network:connect"},
	}
}

func (p *recordingApplicationGatewayPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingApplicationGatewayPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingApplicationGatewayPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var input gateprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &input); err != nil {
		return pluginprotocol.Result{}, err
	}
	response := gateprotocol.Response{Protocol: gateprotocol.Version, RequestID: input.RequestID, OK: true}
	switch input.Operation {
	case gateprotocol.OperationPrepare:
		for index, route := range input.Routes {
			gatewayPort := route.GatewayPort
			if gatewayPort == 0 {
				gatewayPort = 38000 + index
			}
			backendPorts := append([]int(nil), route.BackendPorts...)
			if len(backendPorts) != route.Replicas {
				backendPorts = make([]int, route.Replicas)
			}
			for replica := range backendPorts {
				if backendPorts[replica] == 0 {
					backendPorts[replica] = 39000 + index*100 + replica
				}
			}
			response.Routes = append(response.Routes, gateprotocol.RouteStatus{
				ServiceID: route.ServiceID, Endpoint: route.Endpoint, GatewayPort: gatewayPort, BackendPorts: backendPorts,
			})
		}
	case gateprotocol.OperationActivate:
		response.Running = true
		for _, route := range input.Routes {
			response.Routes = append(response.Routes, gateprotocol.RouteStatus{
				ServiceID: route.ServiceID, Endpoint: route.Endpoint, GatewayPort: route.GatewayPort, BackendPorts: append([]int(nil), route.BackendPorts...),
			})
		}
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Status: "accepted", Payload: payload}, nil
}

func applicationGatewayManifest(pkg *recordingApplicationGatewayPackage) PluginManifest {
	return PluginManifest{
		ID: pkg.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceAction, pluginprotocol.SurfaceReconciliation, pluginprotocol.SurfaceObservation,
		},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{applicationGatewayPackageCapability},
		Permissions:  []string{"network:listen", "network:connect"},
		Requires: []PackageRequirement{
			{PackageID: hostBrokerPackageID, Capability: string(hostprotocol.CapabilityNetworkListen), Role: PackageRoleOrganizer},
			{PackageID: hostBrokerPackageID, Capability: string(hostprotocol.CapabilityNetworkConnect), Role: PackageRoleOrganizer},
		},
	}
}

func TestApplicationGatewayUsesSelectedOrganizerAndExactHostPermits(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	gatewayPackage := &recordingApplicationGatewayPackage{}
	broker := &recordingHostBrokerPackage{allowed: true}
	supervisor.SetPlugin(gatewayPackage)
	supervisor.SetPlugin(broker)
	manifests := []PluginManifest{applicationGatewayManifest(gatewayPackage), hostBrokerManifest(broker)}
	for _, manifest := range manifests {
		supervisor.activePluginManifests[manifest.ID] = manifest
	}
	supervisor.configureApplicationGatewayPackagesLocked(manifests)

	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{ID: "gateway-test", Configured: true}, manifests)
	if _, ok := supervisor.pocketController.gateway.(*packageApplicationGateway); !ok {
		t.Fatalf("explicit composition did not select the Application Gateway Organizer: %T", supervisor.pocketController.gateway)
	}

	plan := PocketPlan{
		PocketID: "pocket:gateway", Items: []PlannedItem{{ItemID: "api", Replicas: 2}},
		Routes: []PlannedRoute{{ToService: "api", Endpoint: "http", Protocol: "http", Visibility: "application", Hostname: "api.example.test"}},
	}
	prepared, err := supervisor.pocketController.gateway.Prepare(context.Background(), plan)
	if err != nil {
		t.Fatalf("prepare selected application gateway: %v", err)
	}
	if got := prepared.Routes[0]; got.GatewayPort != 38000 || len(got.BackendPorts) != 2 || got.BackendPorts[0] != 39000 || got.BackendPorts[1] != 39001 {
		t.Fatalf("Organizer preparation was not persisted into the Pocket plan: %+v", got)
	}
	if err := supervisor.pocketController.gateway.Activate(context.Background(), prepared); err != nil {
		t.Fatalf("activate selected application gateway: %v", err)
	}
	lifecycle := make([]PluginInvocation, 0, 2)
	for _, invocation := range gatewayPackage.invocations {
		if invocation.Operation == pluginprotocol.OperationApply {
			lifecycle = append(lifecycle, invocation)
		}
	}
	if len(lifecycle) != 2 {
		t.Fatalf("expected prepare and activate Organizer invocations, got %+v", gatewayPackage.invocations)
	}
	if len(lifecycle[0].HostDecisions) != 2 || len(lifecycle[1].HostDecisions) != 2 {
		t.Fatalf("Organizer did not receive exact listener and upstream permits: %+v", lifecycle)
	}
	if len(broker.requests) != 4 {
		t.Fatalf("expected four exact Host Broker requests, got %+v", broker.requests)
	}
	listeners := broker.requests[:2]
	if listeners[0].Network == nil || listeners[0].Network.Host != "0.0.0.0" || listeners[0].Network.Port != 0 || listeners[0].Network.Scope != hostprotocol.NetworkScopeApplication {
		t.Fatalf("gateway listener permit is not exact and application-scoped: %+v", listeners[0])
	}
	if listeners[1].Network == nil || listeners[1].Network.Host != "127.0.0.1" || listeners[1].Network.Port != 0 || listeners[1].Network.Scope != hostprotocol.NetworkScopeApplication {
		t.Fatalf("private backend allocation permit is not exact and application-scoped: %+v", listeners[1])
	}
	for index, port := range []int{39000, 39001} {
		request := broker.requests[index+2]
		if request.Network == nil || request.Network.Operation != "connect" || request.Network.Host != "127.0.0.1" || request.Network.Port != port || request.Network.Scope != "" {
			t.Fatalf("upstream permit %d is not exact: %+v", index, request)
		}
	}
}

func TestExplicitCompositionFailsClosedWithoutApplicationGatewayOrganizer(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	server := NewServer(HostDesktop, NewCatalog(nil), supervisor.store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{ID: "kernel-only", Configured: true}, nil)
	_, err := supervisor.pocketController.gateway.Prepare(context.Background(), PocketPlan{
		PocketID: "pocket:missing", Items: []PlannedItem{{ItemID: "api", Replicas: 1}},
		Routes: []PlannedRoute{{ToService: "api", Endpoint: "http", Protocol: "http", Visibility: "application", Hostname: "api.example.test"}},
	})
	if !errors.Is(err, ErrApplicationGatewayPackageUnavailable) {
		t.Fatalf("explicit composition fell back to runtime networking: %v", err)
	}
}

func TestExecutableApplicationGatewayPackageUsesPersistentIPC(t *testing.T) {
	gatewayBinary := builtPackageDriverForTest(t, "xallet-package-application-gateway")
	brokerBinary := builtPackageDriverForTest(t, "xallet-package-host-broker")
	root := packageIPCWorkspaceForTest(t)
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	gatewayManifest := applicationGatewayManifest(&recordingApplicationGatewayPackage{})
	gatewayManifest.Executable, gatewayManifest.Transport = gatewayBinary, "ipc"
	brokerManifest := hostBrokerManifest(&recordingHostBrokerPackage{})
	brokerManifest.Executable, brokerManifest.Transport = brokerBinary, "ipc"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{gatewayManifest, brokerManifest}); err != nil {
		t.Fatalf("start Application Gateway Organizer: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop Application Gateway Organizer: %v", err)
		}
	})

	plan := PocketPlan{
		PocketID: "pocket:gateway-ipc", Items: []PlannedItem{{ItemID: "api", Replicas: 1}},
		Routes: []PlannedRoute{{ToService: "api", Endpoint: "http", Protocol: "http", Visibility: "application", Hostname: "api.example.test"}},
	}
	prepared, err := supervisor.pocketController.gateway.Prepare(ctx, plan)
	if err != nil {
		t.Fatalf("prepare Application Gateway Organizer over IPC: %v", err)
	}
	t.Cleanup(func() { _ = supervisor.pocketController.gateway.Stop(context.Background(), prepared.PocketID) })
	if err := supervisor.pocketController.gateway.Activate(ctx, prepared); err != nil {
		t.Fatalf("activate Application Gateway Organizer over IPC: %v", err)
	}
	if prepared.Routes[0].GatewayPort < 1 || len(prepared.Routes[0].BackendPorts) != 1 {
		t.Fatalf("IPC Organizer did not return prepared ports: %+v", prepared.Routes[0])
	}
	endpoint, err := packageIPCEndpoint(root, "xallet.io/application-gateway")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(endpoint); err != nil {
		t.Fatalf("Application Gateway Organizer IPC endpoint was not created: %v", err)
	}
}

func builtPackageDriverForTest(t *testing.T, name string) string {
	t.Helper()
	binary := filepath.Join(testRepositoryRoot(t), "dist", "packages", name)
	if goruntime.GOOS == "windows" {
		binary += ".exe"
	}
	if info, err := os.Stat(binary); err != nil || info.IsDir() {
		t.Skipf("run npm run build:packages before executable Package acceptance test: %v", err)
	}
	return binary
}
