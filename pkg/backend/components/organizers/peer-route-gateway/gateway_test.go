package peerroutegateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretdeliveryprotocol "github.com/xallet/xallet/protocol/secretdelivery"
	"github.com/xallet/xallet/sdk/hostpermit"
	"github.com/xallet/xallet/sdk/networktarget"
)

type staticSecrets struct {
	value string
}

func (resolver staticSecrets) Resolve(_ context.Context, reference secretdeliveryprotocol.Reference) (string, error) {
	return resolver.value, reference.Validate()
}

type permittedFacade struct {
	request   pluginprotocol.Request
	targetURL string
}

func (facade permittedFacade) Forward(_ context.Context, leaseID, method, requestURI string, _ [sha256.Size]byte) (peerroute.FacadeResponse, error) {
	intent, err := networktarget.ConnectIntent(facade.targetURL + requestURI)
	if err != nil {
		return peerroute.FacadeResponse{}, err
	}
	wanted, err := hostpermit.Request(facade.request, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &intent
	})
	if err != nil {
		return peerroute.FacadeResponse{}, err
	}
	permit, err := hostprotocol.NewCapabilityPermit(wanted, time.Now().UTC(), time.Minute)
	if err != nil {
		return peerroute.FacadeResponse{}, err
	}
	call := peerroute.NewFacadeRequest("forward:test", DefaultPackageID, "session", leaseID, method, requestURI, peerroute.EncodeBodyDigest(sha256.Sum256(nil)))
	return peerroute.NewFacadeResponse(call, facade.targetURL+requestURI, peerroute.SigningHeaders{
		SourceNodeID: "node-source", RouteLeaseID: leaseID, Timestamp: time.Now().UTC(), Signature: "signed-digest",
	}, hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: wanted.RequestID, Capability: hostprotocol.CapabilityNetworkConnect,
		Allowed: true, Code: "allowed", Reason: "allowed", EnforcedAt: time.Now().UTC(), Permit: &permit,
	}), nil
}

func TestHandlerBindsCredentialedListenerAndForwardsWithFreshPermit(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		if request.URL.RequestURI() != "/v1/items?q=one" || string(body) != "private body" {
			t.Errorf("unexpected upstream request: uri=%q body=%q", request.URL.RequestURI(), body)
		}
		if request.Header.Get("Authorization") != "" || request.Header.Get("X-Xallet-Peer-Source") != "node-source" || request.Header.Get("X-Xallet-Peer-Signature") != "signed-digest" {
			t.Errorf("private or signed headers are wrong: %+v", request.Header)
		}
		_, _ = response.Write([]byte("peer-routed"))
	}))
	defer upstream.Close()

	input := peerroute.NewRequest("peer-route:lease-one:bind", peerroute.OperationBind, "lease-one")
	input.PocketID = "pocket-one"
	input.ItemID = "web"
	input.Hostname = "api.example.xt"
	input.RouteProtocol = "http"
	input.SecretDeliveries = []secretdeliveryprotocol.Reference{{EnvironmentKey: peerroute.CredentialEnvironment, Handle: "opaque-credential"}}
	request := peerRoutePluginRequest(t, input, pluginprotocol.OperationApply, []string{
		peerroute.Capability, peerroute.ListenCapability, string(hostprotocol.CapabilityNetworkListen), string(hostprotocol.CapabilityNetworkConnect),
	})
	request.SecretRefs = []packageprotocol.SecretReference{{Name: secretdeliveryprotocol.ReferenceName, Capability: secretdeliveryprotocol.Capability}}
	request.HostDecisions = []hostprotocol.EnforcementDecision{peerRoutePermit(t, request, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 0, Scope: hostprotocol.NetworkScopePeerRoute}
	})}
	handler := NewHandler(Config{
		Secrets:   staticSecrets{value: "local-route-token"},
		Facade:    permittedFacade{request: request, targetURL: upstream.URL},
		Transport: upstream.Client().Transport,
	})
	bound := decodePeerRouteResult(t, input, request, handler.HandleContext(context.Background(), request))
	if !bound.Running || bound.Port < 1 {
		t.Fatalf("peer-route listener did not start: %+v", bound)
	}
	t.Cleanup(handler.stopAll)

	localURL := "http://127.0.0.1:" + strconv.Itoa(bound.Port) + "/v1/items?q=one"
	unauthorized, err := http.Get(localURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthorized.Body.Close()
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.StatusCode)
	}
	forward, err := http.NewRequest(http.MethodPost, localURL, strings.NewReader("private body"))
	if err != nil {
		t.Fatal(err)
	}
	forward.SetBasicAuth("xallet", "local-route-token")
	response, err := http.DefaultClient.Do(forward)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || string(body) != "peer-routed" {
		t.Fatalf("peer-route response = %d %q", response.StatusCode, body)
	}
}

func TestHandlerFailsClosedWithoutDeclaredSecretDelivery(t *testing.T) {
	input := peerroute.NewRequest("peer-route:missing-secret", peerroute.OperationBind, "lease-one")
	input.PocketID, input.ItemID, input.Hostname, input.RouteProtocol = "pocket-one", "web", "api.example.xt", "http"
	input.SecretDeliveries = []secretdeliveryprotocol.Reference{{EnvironmentKey: peerroute.CredentialEnvironment, Handle: "opaque-credential"}}
	request := peerRoutePluginRequest(t, input, pluginprotocol.OperationApply, []string{peerroute.Capability})
	response := NewHandler(Config{}).Handle(request)
	if response.OK || response.Error == "" {
		t.Fatalf("bind without secret-delivery declaration was accepted: %+v", response)
	}
}

func peerRoutePluginRequest(t *testing.T, input peerroute.Request, operation string, capabilities []string) pluginprotocol.Request {
	t.Helper()
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: input.RequestID, Operation: operation,
		Plugin: DefaultPackageID, PackageID: DefaultPackageID, NodeID: "node-main", Kind: pluginprotocol.KindOrganizer,
		PocketID: input.PocketID, ItemID: input.ItemID, LoadID: "peer-route:" + input.LeaseID, Intent: payload,
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: "peer-route:" + input.LeaseID,
			Decision: packageprotocol.AuthorizationApproved, Action: operation, Capability: "organizer." + operation,
			PackageID: DefaultPackageID, NodeID: "node-main", PocketID: input.PocketID, ItemID: input.ItemID,
			CapabilityContext: append([]string(nil), capabilities...),
		},
	}
}

func peerRoutePermit(t *testing.T, request pluginprotocol.Request, capability hostprotocol.Capability, bind func(*hostprotocol.EnforcementRequest)) hostprotocol.EnforcementDecision {
	t.Helper()
	wanted, err := hostpermit.Request(request, capability, bind)
	if err != nil {
		t.Fatal(err)
	}
	permit, err := hostprotocol.NewCapabilityPermit(wanted, time.Now().UTC(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: wanted.RequestID, Capability: capability,
		Allowed: true, Code: "allowed", Reason: "allowed", EnforcedAt: time.Now().UTC(), Permit: &permit,
	}
}

func decodePeerRouteResult(t *testing.T, input peerroute.Request, request pluginprotocol.Request, response pluginprotocol.Response) peerroute.Response {
	t.Helper()
	if err := pluginprotocol.ValidateResponse(request, response); err != nil {
		t.Fatalf("invalid plugin response: %v (%+v)", err, response)
	}
	if !response.OK || response.Result == nil {
		t.Fatalf("peer-route request failed: %+v", response)
	}
	var result peerroute.Response
	if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
		t.Fatal(err)
	}
	if err := result.Validate(input); err != nil {
		t.Fatalf("invalid peer-route result: %v (%+v)", err, result)
	}
	return result
}
