package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	extension "github.com/akive/xallet/backend/protocol/extension"
)

func extensionTestDescriptor() extension.Descriptor {
	return extension.Descriptor{Protocol: extension.Version, ID: "example.extension", Version: "1.0.0", Modes: []extension.Mode{extension.ModeProcessIPC}, Contributions: []extension.Contribution{{ID: "test", Point: extension.PointAPIInterface, ContractVersion: extension.Version}}}
}

func TestExtensionStdioRoundTripsFrames(t *testing.T) {
	var input bytes.Buffer
	encoder := json.NewEncoder(&input)
	requests := []extension.IPCRequest{
		{Protocol: extension.IPCVersion, RequestID: "handshake", Operation: extension.IPCHandshake},
		{Protocol: extension.IPCVersion, RequestID: "health", Operation: extension.IPCHealth},
	}
	for _, request := range requests {
		if err := encoder.Encode(request); err != nil {
			t.Fatal(err)
		}
	}
	var output bytes.Buffer
	if err := ServeExtensionStdio(context.Background(), &input, &output, func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
		if request.Operation == extension.IPCHandshake {
			return extension.IPCResponse{OK: true, Descriptor: extensionTestDescriptor()}
		}
		return extension.IPCResponse{OK: true}
	}); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&output)
	for _, request := range requests {
		var response extension.IPCResponse
		if err := decoder.Decode(&response); err != nil {
			t.Fatal(err)
		}
		if err := response.Validate(request); err != nil || !response.OK {
			t.Fatalf("stdio response for %s = %+v, %v", request.Operation, response, err)
		}
	}
}

func TestExtensionIPCRoundTripsHandshakeAndInvocation(t *testing.T) {
	endpoint := fmt.Sprintf("/tmp/xallet-ext-%d.sock", os.Getpid())
	server, err := NewExtensionServer(endpoint, func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
		switch request.Operation {
		case extension.IPCHandshake:
			return extension.IPCResponse{OK: true, Descriptor: extensionTestDescriptor()}
		case extension.IPCHealth:
			return extension.IPCResponse{OK: true}
		default:
			return extension.IPCResponse{Error: "unsupported"}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	done := make(chan error, 1)
	go func() { done <- server.Serve(context.Background()) }()
	request := extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: "handshake", Operation: extension.IPCHandshake}
	response, err := ExtensionCall(context.Background(), endpoint, request)
	if err != nil || response.Descriptor.ID != "example.extension" {
		t.Fatalf("handshake = %+v, %v", response, err)
	}
	response, err = ExtensionCall(context.Background(), endpoint, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: "health", Operation: extension.IPCHealth})
	if err != nil || !response.OK {
		t.Fatalf("health = %+v, %v", response, err)
	}
	_ = server.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestPersistentExtensionIPCClientPreservesFrameBoundaries(t *testing.T) {
	endpoint := fmt.Sprintf("/tmp/xallet-ext-persistent-%d.sock", os.Getpid())
	server, err := NewExtensionServer(endpoint, func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
		if request.Operation == extension.IPCHandshake {
			return extension.IPCResponse{OK: true, Descriptor: extensionTestDescriptor()}
		}
		return extension.IPCResponse{OK: true}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	done := make(chan error, 1)
	go func() { done <- server.Serve(context.Background()) }()
	client, err := DialExtension(context.Background(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, request := range []extension.IPCRequest{
		{Protocol: extension.IPCVersion, RequestID: "handshake", Operation: extension.IPCHandshake},
		{Protocol: extension.IPCVersion, RequestID: "health", Operation: extension.IPCHealth},
		{Protocol: extension.IPCVersion, RequestID: "drain", Operation: extension.IPCDrain},
	} {
		response, err := client.Call(context.Background(), request)
		if err != nil || !response.OK {
			t.Fatalf("persistent call %s = %+v, %v", request.Operation, response, err)
		}
	}
	_ = server.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
