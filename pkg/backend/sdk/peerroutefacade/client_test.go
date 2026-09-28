package peerroutefacade

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	hostprotocol "github.com/xallet/xallet/protocol/host"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

func TestClientCallsTypedPeerRouteFacade(t *testing.T) {
	endpoint := facadeEndpointForTest()
	server, err := transportipc.NewPeerRouteFacadeServer(endpoint, func(_ context.Context, request peerroute.FacadeRequest) peerroute.FacadeResponse {
		if request.PackageID != "xallet.io/peer-route-gateway" || request.Session != "session-one" {
			return peerroute.ErrorFacadeResponse(request, "not authorized")
		}
		return peerroute.NewFacadeResponse(request, "https://peer.example/route", peerroute.SigningHeaders{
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
	client := &Client{Endpoint: endpoint, PackageID: "xallet.io/peer-route-gateway", Session: "session-one"}
	response, err := client.Forward(context.Background(), "lease-one", "GET", "/status", sha256.Sum256(nil))
	if err != nil {
		t.Fatal(err)
	}
	if response.Signing.RouteLeaseID != "lease-one" {
		t.Fatalf("unexpected response: %+v", response)
	}
}

func facadeEndpointForTest() string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf(`\\.\pipe\xallet-peer-route-%d`, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s/xallet-peer-route-%d.sock", os.TempDir(), time.Now().UnixNano())
}
