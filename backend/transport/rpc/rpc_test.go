package rpc

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/akive/xallet/backend/protocol"
)

func TestAuthenticatedPackageRPC(t *testing.T) {
	rootCert, rootKey := testCertificateAuthority(t)
	rootPool := x509.NewCertPool()
	rootPool.AddCert(rootCert)

	serverCertificate := testCertificate(t, rootCert, rootKey, "server-node", true)
	clientCertificate := testCertificate(t, rootCert, rootKey, "client-node", false)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(ServerConfig{
		Listener:           listener,
		NodeID:             "server-node",
		AllowedPeerNodeIDs: []string{"client-node"},
		TLSConfig:          &tls.Config{Certificates: []tls.Certificate{serverCertificate}, ClientCAs: rootPool},
		Handler: func(_ context.Context, request protocol.Request) protocol.Response {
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
		TLSConfig:            &tls.Config{Certificates: []tls.Certificate{clientCertificate}, RootCAs: rootPool, ServerName: "xallet.test"},
	}, protocol.Request{
		Protocol:  protocol.PackageProtocolVersion,
		RequestID: "rpc-request-1",
		PackageID: "xallet.worker.test",
		NodeID:    "server-node",
		Operation: "observe",
		Deadline:  time.Now().Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.RequestID != "rpc-request-1" {
		t.Fatalf("unexpected response: %+v", response)
	}
}

func TestAuthenticatedPackageRPCRejectsUnknownPeer(t *testing.T) {
	rootCert, rootKey := testCertificateAuthority(t)
	rootPool := x509.NewCertPool()
	rootPool.AddCert(rootCert)
	serverCertificate := testCertificate(t, rootCert, rootKey, "server-node", true)
	unknownCertificate := testCertificate(t, rootCert, rootKey, "unknown-node", false)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(ServerConfig{
		Listener:           listener,
		NodeID:             "server-node",
		AllowedPeerNodeIDs: []string{"client-node"},
		TLSConfig:          &tls.Config{Certificates: []tls.Certificate{serverCertificate}, ClientCAs: rootPool},
		Handler: func(_ context.Context, request protocol.Request) protocol.Response {
			return protocol.NewResponse(request, nil)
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

	_, err = Call(context.Background(), ClientConfig{
		Address:              server.Addr().String(),
		ExpectedServerNodeID: "server-node",
		TLSConfig:            &tls.Config{Certificates: []tls.Certificate{unknownCertificate}, RootCAs: rootPool, ServerName: "xallet.test"},
	}, protocol.Request{Protocol: protocol.PackageProtocolVersion, RequestID: "rpc-request-2", PackageID: "xallet.worker.test", NodeID: "server-node", Operation: "observe"})
	if err == nil {
		t.Fatal("expected unknown peer to be rejected")
	}
}

func testCertificateAuthority(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Xallet Test CA"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return certificate, key
}

func testCertificate(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, nodeID string, server bool) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	identityURI, err := NodeIdentityURI(nodeID)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(int64(len(nodeID) + 10)), Subject: pkix.Name{CommonName: nodeID}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"xallet.test"}, URIs: []*url.URL{identityURI}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	if server {
		template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}
