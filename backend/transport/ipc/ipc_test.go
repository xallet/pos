package ipc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/akive/xallet/backend/protocol"
)

func TestPackageIPCRequestResponse(t *testing.T) {
	endpoint := testEndpoint(t)
	server, err := NewServer(endpoint, func(_ context.Context, request protocol.Request) protocol.Response {
		return protocol.NewResponse(request, json.RawMessage(`{"status":"ready"}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(context.Background()) }()

	response, err := Call(context.Background(), endpoint, protocol.Request{
		Protocol: protocol.PackageProtocolVersion, RequestID: "request-1", PackageID: "xallet.builder.node", Operation: "observe", Deadline: time.Now().Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.RequestID != "request-1" {
		t.Fatalf("unexpected response: %+v", response)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-serveDone; err != nil {
		t.Fatal(err)
	}
}
