package peerroute

import (
	"crypto/sha256"
	"testing"
	"time"

	hostprotocol "github.com/xallet/xallet/protocol/host"
	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

func TestBindContractCarriesOnlyOpaqueCredentialReference(t *testing.T) {
	request := NewRequest("peer-route:bind", OperationBind, "lease-one")
	request.PocketID = "pocket-one"
	request.ItemID = "web"
	request.Hostname = "api.example.xt"
	request.RouteProtocol = "http"
	request.SecretDeliveries = []secretdelivery.Reference{{EnvironmentKey: CredentialEnvironment, Handle: "opaque-handle"}}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := request.SecretDeliveries[0].Handle; got != "opaque-handle" {
		t.Fatalf("credential reference changed: %q", got)
	}
	response := NewResponse(request)
	response.Running = true
	response.Port = 39090
	if err := response.Validate(request); err != nil {
		t.Fatal(err)
	}
}

func TestFacadeContractRequiresDigestHTTPSAndConnectPermit(t *testing.T) {
	digest := sha256.Sum256([]byte("private body"))
	request := NewFacadeRequest("forward:1", "xallet.io/peer-route-gateway", "session", "lease-one", "POST", "/v1/items?q=one", EncodeBodyDigest(digest))
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	decision := hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: "peer-route:lease-one", Capability: hostprotocol.CapabilityNetworkConnect,
		Allowed: true, Code: "allowed", Reason: "allowed", EnforcedAt: time.Now().UTC(), Permit: &hostprotocol.CapabilityPermit{},
	}
	response := NewFacadeResponse(request, "https://peer.example/api/peer-gateway/lease-one/v1/items?q=one", SigningHeaders{
		SourceNodeID: "node-one", RouteLeaseID: "lease-one", Timestamp: time.Now().UTC(), Signature: "signature",
	}, decision)
	if err := response.Validate(request); err != nil {
		t.Fatal(err)
	}
	response.TargetURL = "http://peer.example/private"
	if err := response.Validate(request); err == nil {
		t.Fatal("insecure peer-route target was accepted")
	}
}

func TestFacadeRequestRejectsCONNECTAndMalformedDigest(t *testing.T) {
	request := NewFacadeRequest("forward:1", "xallet.io/peer-route-gateway", "session", "lease-one", "CONNECT", "/", "not-a-digest")
	if err := request.Validate(); err == nil {
		t.Fatal("invalid peer-route facade request was accepted")
	}
}
