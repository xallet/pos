package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	networkprotocol "github.com/xallet/xallet/protocol/network"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
)

type recordingNetworkPackage struct {
	invocation PluginInvocation
}

func (p *recordingNetworkPackage) ID() string { return networkObserverPackageID }

func (p *recordingNetworkPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version}
}

func (p *recordingNetworkPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingNetworkPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingNetworkPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocation = invocation
	var request networkprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(networkprotocol.Response{
		Protocol: networkprotocol.Version, RequestID: request.RequestID, OK: true, Healthy: true,
		StatusCode: 204, Message: "from network Organizer Package",
	})
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestDefaultHealthProberUsesNetworkOrganizerPackage(t *testing.T) {
	plugin := &recordingNetworkPackage{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	supervisor.SetPlugin(&recordingHostBrokerPackage{allowed: true})
	prober := NewDefaultHealthProber(&healthRunner{})
	prober.SetNetworkProbeAdapter(newPackageNetworkProbe(plugin, networkObserverPackageID, "node:main", supervisor))
	prober.SetNetworkFallback(false)
	result := prober.Probe(context.Background(), t.TempDir(), Manifest{ID: "load:one", Health: &HealthCheck{URL: "http://localhost:9876/healthz"}}, nil)
	if !result.Configured || !result.Healthy {
		t.Fatalf("unexpected network Package result: %+v", result)
	}
	var request networkprotocol.Request
	if err := json.Unmarshal(plugin.invocation.Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.URL != "http://localhost:9876/healthz" || request.Operation != networkprotocol.OperationProbe {
		t.Fatalf("unexpected network request: %+v", request)
	}
}

func TestDefaultHealthProberUsesNetworkOrganizerPackageForTCP(t *testing.T) {
	plugin := &recordingNetworkPackage{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	supervisor.SetPlugin(&recordingHostBrokerPackage{allowed: true})
	prober := NewDefaultHealthProber(&healthRunner{})
	prober.SetNetworkProbeAdapter(newPackageNetworkProbe(plugin, networkObserverPackageID, "node:main", supervisor))
	prober.SetNetworkFallback(false)
	result := prober.ProbeTCP(context.Background(), "127.0.0.1:2222", Manifest{
		ID: "load:tcp", ServiceID: "display-provider", ApplicationID: "pocket:display", ItemID: "engine-provider",
	})
	if !result.Configured || !result.Healthy {
		t.Fatalf("unexpected TCP network Package result: %+v", result)
	}
	var request networkprotocol.Request
	if err := json.Unmarshal(plugin.invocation.Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Operation != networkprotocol.OperationProbeTCP || request.Address != "127.0.0.1:2222" || request.URL != "" {
		t.Fatalf("unexpected TCP network request: %+v", request)
	}
	if plugin.invocation.Load.ID != "load:tcp" {
		t.Fatalf("TCP Network Organizer permit was not scoped to the Load: %+v", plugin.invocation)
	}
	if plugin.invocation.PocketID != "pocket:display" || plugin.invocation.ItemID != "engine-provider" ||
		plugin.invocation.Load.ServiceID != "display-provider" {
		t.Fatalf("TCP Network Organizer lost Pocket, Item, or provider identity: %+v", plugin.invocation)
	}
	if len(plugin.invocation.HostDecisions) != 1 || plugin.invocation.HostDecisions[0].Permit == nil {
		t.Fatalf("TCP Network Organizer did not receive an exact Host permit: %+v", plugin.invocation.HostDecisions)
	}
}

func TestDefaultHealthProberDeniesDirectNetworkFallback(t *testing.T) {
	prober := NewDefaultHealthProber(&healthRunner{})
	prober.SetNetworkFallback(false)
	result := prober.Probe(context.Background(), t.TempDir(), Manifest{Health: &HealthCheck{URL: "http://localhost/health"}}, nil)
	if result.Healthy || result.Message != "network health probing is not provided by the active composition" {
		t.Fatalf("expected explicit composition to deny network fallback, got %+v", result)
	}
}

func TestDefaultHealthProberDeniesDirectTCPNetworkFallback(t *testing.T) {
	prober := NewDefaultHealthProber(&healthRunner{})
	prober.SetNetworkFallback(false)
	result := prober.ProbeTCP(context.Background(), "127.0.0.1:2222", Manifest{ID: "load:tcp"})
	if result.Healthy || result.Message != "network health probing is not provided by the active composition" {
		t.Fatalf("expected explicit composition to deny TCP network fallback, got %+v", result)
	}
}

func TestExecutableNetworkObserverPackageUsesPersistentIPC(t *testing.T) {
	binary := executablePackageForTest(t, "xallet-package-network-observer")
	root := packageIPCWorkspaceForTest(t)
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	manifest := PluginManifest{
		ID: networkObserverPackageID, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{"observe", "health"}, Provides: []string{"network.probe"},
		Executable: binary, Transport: "ipc",
	}
	hostBrokerBinary := executablePackageForTest(t, "xallet-package-host-broker")
	hostBrokerManifest := PluginManifest{
		ID: hostBrokerPackageID, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
		Capabilities: []string{"apply", "health"}, Provides: []string{"host.capability.enforce"},
		Executable: hostBrokerBinary, Transport: "ipc",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{manifest, hostBrokerManifest}); err != nil {
		t.Fatalf("start Network Observer Package: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop Network Observer Package: %v", err)
		}
	})
	plugin, ok := supervisor.plugins.Get(networkObserverPackageID)
	if !ok {
		t.Fatal("Network Observer Package was not registered")
	}
	invoker, ok := plugin.(PluginInvoker)
	if !ok {
		t.Fatalf("Network Observer Package is not invokable: %T", plugin)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	prober := NewDefaultHealthProber(&healthRunner{})
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	prober.SetNetworkProbeAdapter(newPackageNetworkProbe(invoker, networkObserverPackageID, identity.NodeID, supervisor))
	prober.SetNetworkFallback(false)
	result := prober.Probe(ctx, root, Manifest{ID: "network-package-load", Health: &HealthCheck{URL: server.URL}}, nil)
	if !result.Configured || !result.Healthy {
		t.Fatalf("executable Network Observer Package did not probe through IPC: %+v", result)
	}
	endpoint, err := packageIPCEndpoint(root, networkObserverPackageID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(endpoint); err != nil {
		t.Fatalf("Network Observer Package IPC endpoint was not created: %v", err)
	}
}

func executablePackageForTest(t *testing.T, name string) string {
	t.Helper()
	// Declarative Builder and installer Manager definitions share reusable
	// driver artifacts. Keep the acceptance cases keyed by Package identity,
	// but resolve their executable through the current driver mapping.
	switch {
	case strings.HasSuffix(name, "-builder"):
		name = "xallet-package-toolchain-observer"
	case strings.HasSuffix(name, "-manager") && name != "xallet-package-installer-manager" && name != "xallet-package-oci-manager":
		name = "xallet-package-installer-manager"
	}
	binary := filepath.Join(testModuleRoot(t), "bin", name)
	if goruntime.GOOS == "windows" {
		binary += ".exe"
	}
	if info, err := os.Stat(binary); err != nil || info.IsDir() {
		t.Skipf("build %s before running executable Package acceptance test", binary)
	}
	return binary
}
