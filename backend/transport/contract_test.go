package transport_test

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
	"strings"
	"testing"
	"time"

	"github.com/akive/xallet/backend/kernel"
	"github.com/akive/xallet/backend/protocol"
	"github.com/akive/xallet/backend/transport"
	"github.com/akive/xallet/backend/transport/ipc"
	"github.com/akive/xallet/backend/transport/memory"
	"github.com/akive/xallet/backend/transport/rpc"
)

func TestPackageContractRunsAcrossMemoryIPCAndAuthenticatedRPC(t *testing.T) {
	stateBroker, err := kernel.NewStateBroker("package:worker/contract", kernel.NewMemoryStateStore())
	if err != nil {
		t.Fatal(err)
	}
	handler := func(ctx context.Context, request protocol.Request) protocol.Response {
		if strings.HasPrefix(request.Operation, "state.") {
			return stateBroker.HandlePackageRequest(ctx, request)
		}
		select {
		case <-ctx.Done():
			return protocol.NewErrorResponse(request, "cancelled", ctx.Err().Error(), true)
		default:
		}
		if request.Operation != "observe" || request.CapabilityContext[0] != "software.observe" {
			return protocol.NewErrorResponse(request, "invalid_request", "contract request was not preserved", false)
		}
		return protocol.NewResponse(request, []byte(`{"status":"ready","source":"contract-handler"}`))
	}

	memoryClient, err := memory.New(handler)
	if err != nil {
		t.Fatal(err)
	}
	clients := []struct {
		name    string
		client  transport.PackageClient
		cleanup func()
	}{
		{name: "memory", client: memoryClient},
	}

	ipcEndpoint := packageContractEndpoint(t)
	ipcServer, err := ipc.NewServer(ipcEndpoint, handler)
	if err != nil {
		t.Fatal(err)
	}
	ipcServeDone := make(chan error, 1)
	go func() { ipcServeDone <- ipcServer.Serve(context.Background()) }()
	clients = append(clients, struct {
		name    string
		client  transport.PackageClient
		cleanup func()
	}{
		name: "ipc",
		client: transport.PackageCallFunc(func(ctx context.Context, request protocol.Request) (protocol.Response, error) {
			return ipc.Call(ctx, ipcEndpoint, request)
		}),
		cleanup: func() {
			_ = ipcServer.Close()
			if err := <-ipcServeDone; err != nil {
				t.Errorf("IPC server stopped with error: %v", err)
			}
		},
	})

	rpcClient, rpcCleanup := startContractRPC(t, handler)
	clients = append(clients, struct {
		name    string
		client  transport.PackageClient
		cleanup func()
	}{name: "rpc", client: rpcClient, cleanup: rpcCleanup})

	for _, candidate := range clients {
		candidate := candidate
		t.Run(candidate.name, func(t *testing.T) {
			if candidate.cleanup != nil {
				defer candidate.cleanup()
			}
			request := protocol.Request{
				Protocol: protocol.PackageProtocolVersion, RequestID: "contract-" + candidate.name,
				PackageID: "package:worker/contract", NodeID: "node:server", WorkerID: "worker:contract",
				Operation: "observe", CapabilityContext: []string{"software.observe"},
				Deadline: time.Now().Add(time.Second),
			}
			response, err := candidate.client.Call(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if !response.OK || response.RequestID != request.RequestID || string(response.Payload) != `{"status":"ready","source":"contract-handler"}` {
				t.Fatalf("unexpected %s response: %+v", candidate.name, response)
			}

			stateRequest := protocol.StateRequest{
				Protocol: protocol.StateProtocolVersion, RequestID: "state-" + candidate.name,
				Operation: protocol.StatePut, PackageID: "package:worker/contract", Namespace: "contract", Key: "cursor",
				Value: []byte(`{"cursor":4}`),
			}
			packageRequest, err := protocol.NewStatePackageRequest(stateRequest)
			if err != nil {
				t.Fatal(err)
			}
			stateResponse, err := candidate.client.Call(context.Background(), packageRequest)
			if err != nil {
				t.Fatal(err)
			}
			decodedState, err := protocol.StateResponseFromPackage(packageRequest, stateResponse)
			if err != nil || !decodedState.OK || decodedState.Value == nil || string(decodedState.Value.Value) != `{"cursor":4}` {
				t.Fatalf("unexpected %s state response: %+v err=%v", candidate.name, decodedState, err)
			}
		})
	}
}

func startContractRPC(t *testing.T, handler rpc.Handler) (transport.PackageClient, func()) {
	t.Helper()
	rootCert, rootKey := contractCertificateAuthority(t)
	rootPool := x509.NewCertPool()
	rootPool.AddCert(rootCert)
	serverCertificate := contractCertificate(t, rootCert, rootKey, "node:server", true)
	clientCertificate := contractCertificate(t, rootCert, rootKey, "node:client", false)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := rpc.NewServer(rpc.ServerConfig{
		Listener: listener, NodeID: "node:server", AllowedPeerNodeIDs: []string{"node:client"},
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{serverCertificate}, ClientCAs: rootPool}, Handler: handler,
	})
	if err != nil {
		t.Fatal(err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(context.Background()) }()
	client := transport.PackageCallFunc(func(ctx context.Context, request protocol.Request) (protocol.Response, error) {
		return rpc.Call(ctx, rpc.ClientConfig{
			Address: server.Addr().String(), ExpectedServerNodeID: "node:server",
			TLSConfig: &tls.Config{Certificates: []tls.Certificate{clientCertificate}, RootCAs: rootPool, ServerName: "xallet.test"},
		}, request)
	})
	return client, func() {
		_ = server.Close()
		if err := <-serveDone; err != nil {
			t.Errorf("RPC server stopped with error: %v", err)
		}
	}
}

func contractCertificateAuthority(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Xallet Contract CA"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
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

func contractCertificate(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, nodeID string, server bool) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	identityURI, err := rpc.NodeIdentityURI(nodeID)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(int64(len(nodeID) + 10)), Subject: pkix.Name{CommonName: nodeID},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"xallet.test"},
		URIs: []*url.URL{identityURI}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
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
