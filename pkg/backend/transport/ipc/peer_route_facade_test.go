package ipc

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	hostprotocol "github.com/xallet/xallet/protocol/host"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
)

func TestPeerRouteFacadeTransportUsesTypedPrivateContract(t *testing.T) {
	endpoint := testEndpoint(t)
	server, err := NewPeerRouteFacadeServer(endpoint, func(_ context.Context, request peerroute.FacadeRequest) peerroute.FacadeResponse {
		return peerroute.NewFacadeResponse(request, "https://peer.example/api/peer-gateway/lease-one/", peerroute.SigningHeaders{
			SourceNodeID: "node-one", RouteLeaseID: request.LeaseID, Timestamp: time.Now().UTC(), Signature: "signature",
		}, hostprotocol.EnforcementDecision{
			Protocol: hostprotocol.Version, RequestID: "peer-route:lease-one", Capability: hostprotocol.CapabilityNetworkConnect,
			Allowed: true, Code: "allowed", Reason: "allowed", EnforcedAt: time.Now().UTC(), Permit: &hostprotocol.CapabilityPermit{},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()
	t.Cleanup(func() {
		_ = server.Close()
		<-done
	})
	digest := sha256.Sum256(nil)
	request := peerroute.NewFacadeRequest("forward:one", "xallet.io/peer-route-gateway", "session", "lease-one", "GET", "/", peerroute.EncodeBodyDigest(digest))
	response, err := PeerRouteFacadeCall(context.Background(), endpoint, request)
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.Signing.RouteLeaseID != "lease-one" || response.HostDecision.Permit == nil {
		t.Fatalf("unexpected peer-route facade response: %+v", response)
	}
}
