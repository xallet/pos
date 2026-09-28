package runtime

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

type recordingPeerRoutePackage struct {
	invocations []PluginInvocation
	port        int
}

func (pkg *recordingPeerRoutePackage) ID() string { return peerRouteGatewayPackageID }

func (pkg *recordingPeerRoutePackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: pkg.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{peerroute.Capability}, Permissions: []string{"network:listen", "network:connect"},
		SecretRefs: []packageprotocol.SecretReference{{Name: secretdelivery.ReferenceName, Capability: secretdelivery.Capability}},
	}
}

func (pkg *recordingPeerRoutePackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (pkg *recordingPeerRoutePackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (pkg *recordingPeerRoutePackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	pkg.invocations = append(pkg.invocations, invocation)
	var input peerroute.Request
	if err := json.Unmarshal(invocation.Intent, &input); err != nil {
		return pluginprotocol.Result{}, err
	}
	response := peerroute.NewResponse(input)
	switch input.Operation {
	case peerroute.OperationBind:
		response.Running = true
		response.Port = pkg.port
	}
	payload, err := json.Marshal(response)
	return pluginprotocol.Result{Status: "accepted", Payload: payload}, err
}

func peerRouteManifest(pkg *recordingPeerRoutePackage) PluginManifest {
	return PluginManifest{
		ID: pkg.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{peerroute.Capability}, Permissions: []string{"network:listen", "network:connect"},
		SecretRefs: []packageprotocol.SecretReference{{Name: secretdelivery.ReferenceName, Capability: secretdelivery.Capability}},
		Requires: []PackageRequirement{
			{PackageID: hostBrokerPackageID, Capability: string(hostprotocol.CapabilityNetworkListen), Role: PackageRoleOrganizer},
			{PackageID: hostBrokerPackageID, Capability: string(hostprotocol.CapabilityNetworkConnect), Role: PackageRoleOrganizer},
		},
	}
}

func TestPeerRouteUsesSelectedOrganizerOpaqueCredentialAndExactHostPermits(t *testing.T) {
	store, control, lease := peerRoutePackageFixture(t)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	pkg := &recordingPeerRoutePackage{port: 39123}
	broker := &recordingHostBrokerPackage{allowed: true}
	supervisor.SetPlugin(pkg)
	supervisor.SetPlugin(broker)
	secretSession, err := supervisor.secretDelivery.RegisterPackage(pkg.ID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := supervisor.peerRouteFacade.RegisterPackage(pkg.ID()); err != nil {
		t.Fatal(err)
	}
	manifests := []PluginManifest{peerRouteManifest(pkg), hostBrokerManifest(broker)}
	for _, manifest := range manifests {
		supervisor.activePluginManifests[manifest.ID] = manifest
	}
	supervisor.configurePeerRouteGatewayPackagesLocked(manifests)
	if _, ok := supervisor.peerRouteGateway.(*packagePeerRouteGateway); !ok {
		t.Fatalf("selected peer-route gateway = %T", supervisor.peerRouteGateway)
	}
	binding, err := supervisor.peerRouteGateway.Bind(control, lease)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(binding.URL)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := parsed.User.Password()
	if token == "" || parsed.Port() != "39123" {
		t.Fatalf("peer-route binding is incomplete: %+v", binding)
	}
	if len(pkg.invocations) != 1 || len(broker.requests) != 1 {
		t.Fatalf("expected one Package and listener permit invocation: package=%d broker=%d", len(pkg.invocations), len(broker.requests))
	}
	listener := broker.requests[0]
	if listener.Network == nil || listener.Network.Scope != hostprotocol.NetworkScopePeerRoute || listener.Network.Host != "0.0.0.0" || listener.Network.Port != 0 {
		t.Fatalf("peer-route listener permit was not exact: %+v", listener)
	}
	var input peerroute.Request
	if err := json.Unmarshal(pkg.invocations[0].Intent, &input); err != nil {
		t.Fatal(err)
	}
	if len(input.SecretDeliveries) != 1 || strings.Contains(string(pkg.invocations[0].Intent), token) || len(pkg.invocations[0].SecretEnvironment) != 0 {
		t.Fatalf("peer-route credential crossed the ordinary Package payload: invocation=%+v input=%+v", pkg.invocations[0], input)
	}
	delivered := supervisor.secretDelivery.Resolve(context.Background(), secretdelivery.NewRequest(
		"verify-peer-route", pkg.ID(), secretSession, input.SecretDeliveries[0].Handle,
	))
	if !delivered.OK || delivered.Value != token {
		t.Fatalf("opaque peer-route credential did not resolve for selected Package: %+v", delivered)
	}
}

func TestPeerRouteFacadeSignsDigestAndIssuesExactTargetPermit(t *testing.T) {
	store, control, lease := peerRoutePackageFixture(t)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	pkg := &recordingPeerRoutePackage{port: 39123}
	broker := &recordingHostBrokerPackage{allowed: true}
	supervisor.SetPlugin(pkg)
	supervisor.SetPlugin(broker)
	for _, manifest := range []PluginManifest{peerRouteManifest(pkg), hostBrokerManifest(broker)} {
		supervisor.activePluginManifests[manifest.ID] = manifest
	}
	session, err := supervisor.peerRouteFacade.RegisterPackage(pkg.ID())
	if err != nil {
		t.Fatal(err)
	}
	input := peerroute.NewRequest("peer-route:bind", peerroute.OperationBind, lease.ID)
	input.PocketID, input.ItemID = lease.PocketID, lease.FromService
	adapter := newPackagePeerRouteGateway(pkg, pkg.ID(), lease.SourceNodeID, supervisor).(*packagePeerRouteGateway)
	invocation, err := adapter.invocation(input, pluginprotocol.OperationApply, []string{
		peerroute.Capability, string(hostprotocol.CapabilityNetworkConnect),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := supervisor.peerRouteFacade.Bind(pkg.ID(), lease.ID, control, invocation); err != nil {
		t.Fatal(err)
	}
	body := []byte("private account payload")
	digest := sha256.Sum256(body)
	request := peerroute.NewFacadeRequest("forward-one", pkg.ID(), session, lease.ID, http.MethodPost, "/v1/private?q=one", peerroute.EncodeBodyDigest(digest))
	response := supervisor.peerRouteFacade.Forward(context.Background(), request)
	if err := response.Validate(request); err != nil {
		t.Fatalf("invalid peer-route facade response: %v (%+v)", err, response)
	}
	if len(broker.requests) != 1 || broker.requests[0].Network == nil || broker.requests[0].Network.Host != "peer.example" || broker.requests[0].Network.Port != 9443 {
		t.Fatalf("peer-route facade did not request the exact HTTPS target permit: %+v", broker.requests)
	}
	identity, _ := store.LocalIdentity()
	publicKey, _ := base64.RawStdEncoding.DecodeString(identity.PublicKey)
	payload := peerGatewaySigningPayloadDigest(identity.NodeID, lease.ID, http.MethodPost, "/api/peer-gateway/"+lease.ID+"/v1/private?q=one", response.Signing.Timestamp, digest)
	signature, _ := base64.RawStdEncoding.DecodeString(response.Signing.Signature)
	if !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(payload), signature) {
		t.Fatal("peer-route facade signature did not bind the body digest and resolved route URI")
	}
	unauthorized := request
	unauthorized.Session = "another-session"
	if denied := supervisor.peerRouteFacade.Forward(context.Background(), unauthorized); denied.OK || denied.Error == "" {
		t.Fatalf("another Package session used the peer-route facade: %+v", denied)
	}
}

func TestExplicitCompositionFailsClosedWithoutPeerRouteOrganizer(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	server := NewServer(HostDesktop, NewCatalog(nil), supervisor.store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{ID: "kernel-only", Configured: true}, nil)
	if _, err := supervisor.peerRouteGateway.Bind(nil, RouteLease{}); !errors.Is(err, ErrPeerRouteGatewayPackageUnavailable) {
		t.Fatalf("explicit composition fell back to direct peer-route networking: %v", err)
	}
}

func TestExecutablePeerRouteOrganizerUsesPersistentIPC(t *testing.T) {
	peerBinary := builtPackageDriverForTest(t, "xallet-package-peer-route-gateway")
	brokerBinary := builtPackageDriverForTest(t, "xallet-package-host-broker")
	root := packageIPCWorkspaceForTest(t)
	store, control, lease := peerRoutePackageFixture(t)
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	peerManifest := peerRouteManifest(&recordingPeerRoutePackage{})
	peerManifest.Executable, peerManifest.Transport = peerBinary, "ipc"
	brokerManifest := hostBrokerManifest(&recordingHostBrokerPackage{})
	brokerManifest.Executable, brokerManifest.Transport = brokerBinary, "ipc"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{peerManifest, brokerManifest}); err != nil {
		t.Fatalf("start Peer Route Gateway Organizer: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop Peer Route Gateway Organizer: %v", err)
		}
	})
	binding, err := supervisor.peerRouteGateway.Bind(control, lease)
	if err != nil {
		t.Fatalf("bind peer route over persistent IPC: %v", err)
	}
	t.Cleanup(func() { supervisor.peerRouteGateway.Stop(lease.ID) })
	parsed, err := url.Parse(binding.URL)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get("http://127.0.0.1:" + parsed.Port() + "/status")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("peer-route Package exposed listener without its delivered credential: %d", response.StatusCode)
	}
}

func peerRoutePackageFixture(t *testing.T) (*Store, *ControlPlane, RouteLease) {
	t.Helper()
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-peer-package", DisplayName: "Peer Package"}); err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	now := time.Now().UTC()
	remote := newTestNodeKey(t)
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-peer-package", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "node-remote", EntityID: "entity-peer-package", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: remote.publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	lease := RouteLease{
		ID: "lease-package-route", EntityID: "entity-peer-package", PocketID: "pocket-package", RouteKey: "web-api",
		SourceNodeID: identity.NodeID, TargetNodeID: "node-remote", FromService: "web", ToService: "api", Endpoint: "http",
		Hostname: "api.package.xt", Protocol: "http", Visibility: "entity", GatewayPort: 8080, Revision: 1,
		Status: RouteLeaseActive, ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now,
	}
	if err := control.UpsertRouteLease(lease); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := control.UpsertEndpoint("node-remote", NodeEndpointInput{
		Capability: peerGatewayCapability, URL: "https://peer.example:9443/api/peer-gateway", Enabled: &enabled,
	}); err != nil {
		t.Fatal(err)
	}
	return store, control, lease
}
