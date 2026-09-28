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

	"github.com/xallet/xallet/protocol"
)

func TestNodeCertificateBindsNodeIDAndProtectedKey(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	certificate, encoded, err := CreateNodeCertificate("node-alpha", privateKey, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(certificate.Certificate) != 1 || encoded == "" {
		t.Fatalf("missing Node certificate: %#v", certificate)
	}
	if err := ValidateNodeCertificate(encoded, "node-alpha", publicKey, now); err != nil {
		t.Fatalf("validate Node certificate: %v", err)
	}
	parsed, err := ParseNodeCertificate(encoded)
	if err != nil {
		t.Fatal(err)
	}
	nodeID, err := NodeIDFromCertificate(parsed)
	if err != nil || nodeID != "node-alpha" {
		t.Fatalf("certificate Node ID = %q, %v", nodeID, err)
	}
	loaded, err := TLSCertificate(encoded, privateKey)
	if err != nil || loaded.Leaf == nil {
		t.Fatalf("rebuild TLS certificate: %#v, %v", loaded, err)
	}
	if err := ValidateNodeCertificate(encoded, "node-other", publicKey, now); err == nil {
		t.Fatal("certificate must not validate for another Node ID")
	}
	otherPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateNodeCertificate(encoded, "node-alpha", otherPublic, now); err == nil {
		t.Fatal("certificate must not validate for another Node key")
	}
}

func TestAuthenticatedPackageRPCSupportsPinnedDynamicPeerTrust(t *testing.T) {
	serverPublic, serverPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientPublic, clientPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	serverCertificate, serverEncoded, err := CreateNodeCertificate("server-node", serverPrivate, now)
	if err != nil {
		t.Fatal(err)
	}
	clientCertificate, clientEncoded, err := CreateNodeCertificate("client-node", clientPrivate, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateNodeCertificate(serverEncoded, "server-node", serverPublic, now); err != nil {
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
	server, err := NewServer(ServerConfig{
		Listener: listener,
		NodeID:   "server-node",
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{serverCertificate},
		},
		VerifyPeer: func(nodeID string, certificate *x509.Certificate) error {
			if nodeID != "client-node" {
				return fmt.Errorf("unexpected verified peer Node ID %q", nodeID)
			}
			return ValidateNodeCertificate(clientEncoded, nodeID, clientPublic, now)
		},
		Handler: func(ctx context.Context, request protocol.Request) protocol.Response {
			peerNodeID, ok := PeerNodeID(ctx)
			if !ok || peerNodeID != "client-node" {
				return protocol.NewErrorResponse(request, "peer_mismatch", "authenticated peer was not propagated", false)
			}
			return protocol.NewResponse(request, []byte(`{"status":"accepted"}`))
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

	response, err := Call(context.Background(), ClientConfig{
		Address:              server.Addr().String(),
		ExpectedServerNodeID: "server-node",
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{clientCertificate},
			RootCAs:      serverPool,
			ServerName:   NodeCertificateServerName,
		},
	}, protocol.Request{
		Protocol: protocol.PackageProtocolVersion, RequestID: "pinned-peer-1",
		PackageID: "xallet.worker.test", NodeID: "server-node", Operation: "observe",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK {
		t.Fatalf("unexpected RPC response: %#v", response)
	}
}
