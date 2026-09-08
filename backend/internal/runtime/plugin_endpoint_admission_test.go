package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func TestRejectedStartupCannotAdoptExistingEndpointThroughHealth(t *testing.T) {
	root, err := os.MkdirTemp("", "xa-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	endpoint := filepath.Join(root, "p.sock")
	descriptor := pluginprotocol.Descriptor{ID: "occupied", Version: "1", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth}}
	var requests atomic.Int32
	server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, r pluginprotocol.Request) pluginprotocol.Response {
		requests.Add(1)
		return pluginprotocol.NewHandshakeResponse(r, descriptor)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go server.Serve(ctx)
	p := NewPersistentProcessPluginWithDescriptor("occupied", "unused", nil, nil, root, endpoint, descriptor)
	if err := p.Start(ctx); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("occupied endpoint: %v", err)
	}
	if state, err := p.CheckHealth(ctx); err == nil || state.Ready {
		t.Fatalf("health adopted unowned listener: %+v %v", state, err)
	}
	if _, err := p.Invoke(ctx, PluginInvocation{Operation: pluginprotocol.OperationHealth}); err == nil {
		t.Fatal("invocation adopted unowned listener")
	}
	if requests.Load() != 0 {
		t.Fatalf("rejected process received %d protocol requests", requests.Load())
	}
}
