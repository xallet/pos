package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func TestPackageDrainWaitsForRealIPCInvocation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	descriptor := pluginprotocol.Descriptor{ID: "drain", Version: "1", Protocol: pluginprotocol.Version,
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindVirtualizer}, Surfaces: []pluginprotocol.Surface{pluginprotocol.SurfaceAction}, Capabilities: []string{pluginprotocol.OperationApply}}
	socketDir, err := os.MkdirTemp("", "xd-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketDir)
	endpoint := filepath.Join(socketDir, "p.sock")
	server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		if request.Operation == pluginprotocol.OperationHandshake {
			return pluginprotocol.NewHandshakeResponse(request, descriptor)
		}
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "accepted"})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go server.Serve(ctx)
	p := NewPersistentProcessPluginWithDescriptor("drain", "unused", nil, nil, t.TempDir(), endpoint, descriptor)
	invoked := make(chan error, 1)
	go func() {
		_, err := p.Invoke(ctx, PluginInvocation{Operation: pluginprotocol.OperationApply})
		invoked <- err
	}()
	select {
	case <-started:
	case err := <-invoked:
		t.Fatalf("invoke failed: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stopped := make(chan error, 1)
	go func() { stopped <- p.Stop(ctx) }()
	for {
		p.invocationMu.Lock()
		draining := p.draining
		p.invocationMu.Unlock()
		if draining {
			break
		}
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	select {
	case err := <-stopped:
		t.Fatalf("stop interrupted live IPC: %v", err)
	default:
	}
	close(release)
	if err := <-invoked; err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
}

func TestPackageStopDrainsAdmittedInvocation(t *testing.T) {
	p := NewProcessPlugin("drain", "unused", nil, nil, t.TempDir())
	if err := p.beginInvocation(); err != nil {
		t.Fatal(err)
	}
	stop := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() { stop <- p.Stop(ctx) }()
	for {
		p.invocationMu.Lock()
		draining := p.draining
		p.invocationMu.Unlock()
		if draining {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("stop did not enter draining")
		case <-time.After(time.Millisecond):
		}
	}
	if _, err := p.Invoke(ctx, PluginInvocation{}); err == nil || !strings.Contains(err.Error(), "draining") {
		t.Fatalf("new invocation during drain: %v", err)
	}
	select {
	case err := <-stop:
		t.Fatalf("stopped before active invocation finished: %v", err)
	default:
	}
	p.endInvocation()
	if err := <-stop; err != nil {
		t.Fatal(err)
	}
	if state := p.LifecycleState(); state.Status != PluginStatusStopped {
		t.Fatalf("state: %+v", state)
	}
}

func TestPackageDrainTimeoutPreservesAdmission(t *testing.T) {
	p := NewProcessPlugin("drain", "unused", nil, nil, t.TempDir())
	if err := p.beginInvocation(); err != nil {
		t.Fatal(err)
	}
	defer p.endInvocation()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := p.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop error: %v", err)
	}
	if p.LifecycleState().Status == PluginStatusStopped {
		t.Fatal("timed out drain marked Package stopped")
	}
	if err := p.beginInvocation(); err != nil {
		t.Fatalf("admission not restored: %v", err)
	}
	p.endInvocation()
}
