package ipc

import (
	"context"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestPersistentPluginIPCClientReusesConnection(t *testing.T) {
	endpoint := testEndpoint(t)
	server, err := NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		if request.Operation == pluginprotocol.OperationHandshake {
			return pluginprotocol.NewHandshakeResponse(request, pluginprotocol.Descriptor{
				ID: "xallet.worker.test", Version: "0.1.0", Protocol: pluginprotocol.Version,
				Kinds:        []pluginprotocol.Kind{pluginprotocol.KindWorker},
				Capabilities: []string{string(pluginprotocol.CapabilityHealth)},
			})
		}
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy"})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(context.Background()) }()
	client, err := DialPlugin(context.Background(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, request := range []pluginprotocol.Request{
		{Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake, Plugin: "xallet.worker.test"},
		{Protocol: pluginprotocol.Version, RequestID: "health-1", Operation: pluginprotocol.OperationHealth, Plugin: "xallet.worker.test", Surface: pluginprotocol.SurfaceObservation},
	} {
		response, callErr := client.Call(context.Background(), request)
		if callErr != nil || !response.OK || response.RequestID != request.RequestID {
			t.Fatalf("unexpected persistent plugin response: %+v err=%v", response, callErr)
		}
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-serveDone; err != nil {
		t.Fatal(err)
	}
}
