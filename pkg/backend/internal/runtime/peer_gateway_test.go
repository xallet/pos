package runtime

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPeerGatewayForwardsOnlySignedTrustedMainPeerRoute(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	local, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	sourceKey := newTestNodeKey(t)
	for _, node := range []NodeRecordInput{
		{NodeID: local.NodeID, EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: local.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "source-main", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: sourceKey.publicKey, TrustLevel: NodeTrustPaired, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" || r.URL.RawQuery != "full=true" {
			t.Errorf("unexpected upstream target %s", r.URL.String())
		}
		if r.Header.Get("X-Xallet-Peer-Source") != "source-main" || r.Header.Get("X-Xallet-Peer-Route") != "lease-peer" {
			t.Errorf("missing source route attribution: %q %q", r.Header.Get("X-Xallet-Peer-Source"), r.Header.Get("X-Xallet-Peer-Route"))
		}
		if r.Header.Get("X-Xallet-Peer-Signature") != "" {
			t.Error("upstream received transport signature")
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("proxied"))
	}))
	defer upstream.Close()
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(upstreamURL.Port())
	if err != nil {
		t.Fatal(err)
	}
	lease := RouteLease{ID: "lease-peer", EntityID: "entity-main", PocketID: "pocket-1", RouteKey: "api", SourceNodeID: "source-main", TargetNodeID: local.NodeID, Protocol: "http", Visibility: "entity", GatewayPort: port, Revision: 1, Status: RouteLeaseActive, ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now}
	if err := control.UpsertRouteLease(lease); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := control.UpsertEndpoint(local.NodeID, NodeEndpointInput{Capability: peerGatewayCapability, URL: "https://target.example/rpc/xallet.peer.v1/route-leases", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	clientRequest, err := control.NewPeerGatewayRequest(lease.ID, http.MethodGet, "/status?verbose=true", nil)
	if err != nil {
		t.Fatal(err)
	}
	if clientRequest.URL.String() != "https://target.example/rpc/xallet.peer.v1/route-leases/lease-peer/status?verbose=true" || clientRequest.Header.Get("X-Xallet-Peer-Source") != local.NodeID || clientRequest.Header.Get("X-Xallet-Peer-Signature") == "" {
		t.Fatalf("unexpected generated peer request: %s %#v", clientRequest.URL.String(), clientRequest.Header)
	}

	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	if err := server.RequireAdminToken("operator"); err != nil {
		t.Fatal(err)
	}
	path := "/rpc/xallet.peer.v1/route-leases/lease-peer/v1/health?full=true"
	body := []byte("request-body")
	payload := peerGatewaySigningPayload("source-main", lease.ID, http.MethodPost, path, now, body)
	signature := ed25519.Sign(sourceKey.privateKey, []byte(payload))
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	request.Header.Set("X-Xallet-Peer-Source", "source-main")
	request.Header.Set("X-Xallet-Peer-Route", lease.ID)
	request.Header.Set("X-Xallet-Peer-Timestamp", now.Format(time.RFC3339Nano))
	request.Header.Set("X-Xallet-Peer-Signature", base64.RawStdEncoding.EncodeToString(signature))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated || response.Body.String() != "proxied" {
		t.Fatalf("gateway response = %d %q", response.Code, response.Body.String())
	}
	audit, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	foundAudit := false
	for _, entry := range audit {
		if entry.Kind == "PEER_GATEWAY_REQUEST_ACCEPTED" && entry.ResourceID == lease.ID {
			foundAudit = true
			if _, hasPath := entry.Details["path"]; hasPath {
				t.Fatalf("peer gateway audit leaked request path: %#v", entry.Details)
			}
			if _, hasBody := entry.Details["body"]; hasBody {
				t.Fatalf("peer gateway audit leaked request body: %#v", entry.Details)
			}
		}
	}
	if !foundAudit {
		t.Fatalf("peer gateway request was not audited: %+v", audit)
	}
	replay := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	replay.Header.Set("X-Xallet-Peer-Source", "source-main")
	replay.Header.Set("X-Xallet-Peer-Route", lease.ID)
	replay.Header.Set("X-Xallet-Peer-Timestamp", now.Format(time.RFC3339Nano))
	replay.Header.Set("X-Xallet-Peer-Signature", base64.RawStdEncoding.EncodeToString(signature))
	replayResponse := httptest.NewRecorder()
	server.Routes().ServeHTTP(replayResponse, replay)
	if replayResponse.Code != http.StatusConflict {
		t.Fatalf("replayed signed request status = %d: %s", replayResponse.Code, replayResponse.Body.String())
	}

	badRequest := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	badRequest.Header.Set("X-Xallet-Peer-Source", "source-main")
	badRequest.Header.Set("X-Xallet-Peer-Route", lease.ID)
	badRequest.Header.Set("X-Xallet-Peer-Timestamp", now.Format(time.RFC3339Nano))
	badRequest.Header.Set("X-Xallet-Peer-Signature", base64.RawStdEncoding.EncodeToString([]byte("invalid")))
	badResponse := httptest.NewRecorder()
	server.Routes().ServeHTTP(badResponse, badRequest)
	if badResponse.Code != http.StatusForbidden {
		t.Fatalf("invalid peer signature status = %d: %s", badResponse.Code, badResponse.Body.String())
	}
}

func TestControlPlaneSignsPeerGatewayRequest(t *testing.T) {
	store, control := newRoutingTestStore(t)
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	request, err := control.SignPeerGatewayRequest("lease-1", http.MethodGet, "/rpc/xallet.peer.v1/route-leases/lease-1/status", []byte("body"))
	if err != nil {
		t.Fatal(err)
	}
	identity, _ := store.LocalIdentity()
	publicKey, err := base64.RawStdEncoding.DecodeString(identity.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	payload := peerGatewaySigningPayload(request.SourceNodeID, request.RouteLeaseID, http.MethodGet, "/rpc/xallet.peer.v1/route-leases/lease-1/status", request.Timestamp, []byte("body"))
	signature, _ := base64.RawStdEncoding.DecodeString(request.Signature)
	if request.SourceNodeID != identity.NodeID || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(payload), signature) {
		t.Fatalf("unexpected peer gateway signature: %+v", request)
	}
}

func TestPeerGatewayRejectsOtherTrustedMainPeerAndUnsupportedOutboundRequest(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	local, _ := store.LocalIdentity()
	sourceKey := newTestNodeKey(t)
	otherKey := newTestNodeKey(t)
	for _, node := range []NodeRecordInput{
		{NodeID: local.NodeID, EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: local.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "route-source", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: sourceKey.publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "other-main", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: otherKey.publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	upstream := httptest.NewServer(http.NotFoundHandler())
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)
	port, _ := strconv.Atoi(upstreamURL.Port())
	lease := RouteLease{ID: "lease-source", EntityID: "entity-main", PocketID: "pocket-1", RouteKey: "api", SourceNodeID: "route-source", TargetNodeID: local.NodeID, Protocol: "http", Visibility: "entity", GatewayPort: port, Revision: 1, Status: RouteLeaseActive, ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now}
	if err := control.UpsertRouteLease(lease); err != nil {
		t.Fatal(err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	path := "/rpc/xallet.peer.v1/route-leases/lease-source/status"
	signature := ed25519.Sign(otherKey.privateKey, []byte(peerGatewaySigningPayload("other-main", lease.ID, http.MethodGet, path, now, nil)))
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("X-Xallet-Peer-Source", "other-main")
	request.Header.Set("X-Xallet-Peer-Route", lease.ID)
	request.Header.Set("X-Xallet-Peer-Timestamp", now.Format(time.RFC3339Nano))
	request.Header.Set("X-Xallet-Peer-Signature", base64.RawStdEncoding.EncodeToString(signature))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("other trusted Main peer status = %d: %s", response.Code, response.Body.String())
	}
	if _, err := control.NewPeerGatewayRequest(lease.ID, http.MethodConnect, "/", nil); err == nil {
		t.Fatal("outbound CONNECT must be rejected")
	}
	if _, err := control.NewPeerGatewayRequest(lease.ID, http.MethodPost, "/", make([]byte, peerGatewayMaxBody+1)); err == nil {
		t.Fatal("oversize outbound body must be rejected")
	}
}

func TestPeerGatewayRequiresHTTPSForCrossComputerRoute(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-secure-peer", DisplayName: "Secure peer"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	local, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	targetKey := newTestNodeKey(t)
	for _, node := range []NodeRecordInput{
		{NodeID: local.NodeID, EntityID: "entity-secure-peer", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: local.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		// Device placement permits a private HTTP endpoint generally. The peer
		// gateway must still reject it because this route leaves this Computer.
		{NodeID: "nearby-main", EntityID: "entity-secure-peer", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: targetKey.publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	lease := RouteLease{ID: "lease-https", EntityID: "entity-secure-peer", PocketID: "pocket", RouteKey: "api", SourceNodeID: local.NodeID, TargetNodeID: "nearby-main", Protocol: "http", Visibility: "entity", GatewayPort: 8080, Revision: 1, Status: RouteLeaseActive, ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now}
	if err := control.UpsertRouteLease(lease); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := control.UpsertEndpoint("nearby-main", NodeEndpointInput{Capability: peerGatewayCapability, URL: "http://192.168.1.20:8090/rpc/xallet.peer.v1/route-leases", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.NewPeerGatewayRequest(lease.ID, http.MethodGet, "/ready", nil); err == nil || !strings.Contains(err.Error(), "requires https") {
		t.Fatalf("private HTTP peer gateway must be rejected, err=%v", err)
	}
}

func TestPeerGatewayConnectsTwoTrustedMainPeersEndToEnd(t *testing.T) {
	storeA, controlA := newRoutingTestStore(t)
	storeB, controlB := newRoutingTestStore(t)
	for _, control := range []*ControlPlane{controlA, controlB} {
		if _, err := control.PutEntity(EntityInput{ID: "entity-peer", DisplayName: "Peer Entity"}); err != nil {
			t.Fatal(err)
		}
	}
	identityA, _ := storeA.LocalIdentity()
	identityB, _ := storeB.LocalIdentity()
	now := time.Now().UTC()
	nodeA := NodeRecordInput{NodeID: identityA.NodeID, EntityID: "entity-peer", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identityA.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now}
	nodeB := NodeRecordInput{NodeID: identityB.NodeID, EntityID: "entity-peer", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: identityB.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now}
	for _, entry := range []struct {
		store *Store
		nodes []NodeRecordInput
	}{{storeA, []NodeRecordInput{nodeA, nodeB}}, {storeB, []NodeRecordInput{nodeB, nodeA}}} {
		for _, node := range entry.nodes {
			if _, err := entry.store.UpsertNode(node); err != nil {
				t.Fatal(err)
			}
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ready" {
			t.Errorf("upstream path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte("remote-ready"))
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)
	port, _ := strconv.Atoi(upstreamURL.Port())
	lease := RouteLease{ID: "lease-a-to-b", EntityID: "entity-peer", PocketID: "pocket-peer", RouteKey: "api", SourceNodeID: identityA.NodeID, TargetNodeID: identityB.NodeID, Protocol: "http", Visibility: "entity", GatewayPort: port, Revision: 1, Status: RouteLeaseActive, ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now}
	for _, control := range []*ControlPlane{controlA, controlB} {
		if err := control.UpsertRouteLease(lease); err != nil {
			t.Fatal(err)
		}
	}
	enabled := true
	if _, err := controlA.UpsertEndpoint(identityB.NodeID, NodeEndpointInput{Capability: peerGatewayCapability, URL: "https://peer-b.example/rpc/xallet.peer.v1/route-leases", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	serverB := NewServer(HostDesktop, NewCatalog(nil), storeB, NewSupervisor(t.TempDir(), HostDesktop, storeB, &fakeRunner{}))
	if err := serverB.RequireAdminToken("operator"); err != nil {
		t.Fatal(err)
	}
	request, err := controlA.NewPeerGatewayRequest(lease.ID, http.MethodGet, "/api/ready", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		serverB.Routes().ServeHTTP(recorder, request)
		return recorder.Result(), nil
	})}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("peer response = %d", response.StatusCode)
	}
	result, err := io.ReadAll(response.Body)
	if err != nil || string(result) != "remote-ready" {
		t.Fatalf("peer response body = %q, err=%v", result, err)
	}
}
