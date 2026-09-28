package rpc

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/xallet/xallet/protocol/nodecontrol"
)

func TestNodeControlRPCUsesPinnedMutualTLSAndTargetedEnvelope(t *testing.T) {
	serverPublic, serverPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientPublic, clientPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	serverCertificate, serverEncoded, err := CreateNodeCertificate("node-server", serverPrivate, now)
	if err != nil {
		t.Fatal(err)
	}
	clientCertificate, clientEncoded, err := CreateNodeCertificate("node-client", clientPrivate, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateNodeCertificate(serverEncoded, "node-server", serverPublic, now); err != nil {
		t.Fatal(err)
	}
	serverPool, err := CertificatePool(serverEncoded)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewNodeControlServer(NodeControlServerConfig{
		Listener: listener,
		NodeID:   "node-server",
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{serverCertificate},
		},
		VerifyPeer: func(nodeID string, _ *x509.Certificate) error {
			if nodeID != "node-client" {
				return fmt.Errorf("unexpected peer %q", nodeID)
			}
			return ValidateNodeCertificate(clientEncoded, nodeID, clientPublic, now)
		},
		Handler: func(ctx context.Context, request nodecontrol.Request) nodecontrol.Response {
			peerNodeID, ok := PeerNodeID(ctx)
			if !ok || peerNodeID != request.SourceNodeID {
				return nodecontrol.NewErrorResponse(request, "peer_mismatch", "TLS peer does not match source Node", false)
			}
			return nodecontrol.NewResponse(request, []byte(`{"status":"accepted"}`))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(context.Background()) }()
	defer func() {
		_ = server.Close()
		if err := <-serveDone; err != nil {
			t.Errorf("serve returned error: %v", err)
		}
	}()

	response, err := CallNodeControl(context.Background(), ClientConfig{
		Address:              server.Addr().String(),
		ExpectedServerNodeID: "node-server",
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{clientCertificate},
			RootCAs:      serverPool,
			ServerName:   NodeCertificateServerName,
		},
	}, nodecontrol.Request{
		Protocol: nodecontrol.ProtocolVersion, RequestID: "node-command-1",
		SourceNodeID: "node-client", TargetNodeID: "node-server",
		Operation: nodecontrol.OperationLoadCommand, Payload: []byte(`{"loadId":"load-1"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK {
		t.Fatalf("unexpected response: %#v", response)
	}
}
