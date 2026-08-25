package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"testing"
	"time"

	"github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func TestProcessVirtualizerComponentUsesVersionedStdioProtocol(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "adapter.sh")
	contents := `#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | awk -F'"requestId":"' '{print $2}' | awk -F'"' '{print $1}')
printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"cloudflare\",\"version\":\"0.1.0\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"virtualizer\"],\"capabilities\":[\"apply\",\"remove\"]},\"result\":{\"status\":\"accepted\",\"message\":\"plugin applied\"}}"
`
	if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
		t.Fatalf("write adapter helper: %v", err)
	}

	component := NewProcessVirtualizerComponent("cloudflare", script, nil, nil, root)
	result, err := component.Apply(context.Background(), Manifest{ID: "cloud-load", ServiceID: "worker"}, &Driver{
		Kind: DriverDeployCommand, Provider: "cloudflare", Project: "demo-worker",
	})
	if err != nil {
		t.Fatalf("run adapter component: %v", err)
	}
	if result.Status != "accepted" || result.Message != "plugin applied" {
		t.Fatalf("unexpected component result: %+v", result)
	}

	if _, ok := interface{}(component).(VirtualizerComponent); !ok {
		t.Fatal("process component does not implement VirtualizerComponent")
	}
}

func TestProcessPluginLifecycleReportsReadyHealthStopAndRestart(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "lifecycle.sh")
	contents := `#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | sed -n 's/.*"requestId":"\([^"]*\)".*/\1/p')
case "$request" in
  *'"operation":"handshake"'*) printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"lifecycle\",\"version\":\"0.1.0\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"virtualizer\"],\"capabilities\":[\"apply\",\"health\"],\"surfaces\":[\"action\",\"observation\"]}}" ;;
  *'"operation":"health"'*) printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"result\":{\"status\":\"healthy\"}}" ;;
  *) printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"result\":{\"status\":\"accepted\"}}" ;;
esac
`
	if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
		t.Fatalf("write lifecycle helper: %v", err)
	}
	plugin := NewProcessPluginWithDescriptor("lifecycle", script, nil, nil, root, pluginprotocol.Descriptor{
		ID: "lifecycle", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindVirtualizer},
		Capabilities: []string{string(pluginprotocol.CapabilityApply), string(pluginprotocol.CapabilityHealth)},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
	})
	if state := plugin.LifecycleState(); state.Status != PluginStatusConfigured || state.Ready {
		t.Fatalf("unexpected initial lifecycle state: %+v", state)
	}
	if err := plugin.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state := plugin.LifecycleState(); state.Status != PluginStatusReady || !state.Ready || state.Health != "healthy" {
		t.Fatalf("unexpected ready lifecycle state: %+v", state)
	}
	state, err := plugin.CheckHealth(context.Background())
	if err != nil || state.Health != "healthy" || state.LastHealthAt == nil {
		t.Fatalf("unexpected health state: %+v err=%v", state, err)
	}
	if err := plugin.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Apply(context.Background(), Manifest{ID: "load"}, &Driver{}); err == nil {
		t.Fatal("expected stopped plugin invocation to fail")
	}
	if err := plugin.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state := plugin.LifecycleState(); state.Status != PluginStatusReady || state.RestartCount != 1 {
		t.Fatalf("unexpected restarted lifecycle state: %+v", state)
	}
}

func TestProcessPluginLifecycleReportsHandshakeFailure(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "failing.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatalf("write failing helper: %v", err)
	}
	plugin := NewProcessPlugin("failing", script, nil, nil, root)
	if err := plugin.Start(context.Background()); err == nil {
		t.Fatal("expected failed plugin startup")
	}
	state := plugin.LifecycleState()
	if state.Status != PluginStatusFailed || state.Ready || state.FailureCount != 1 || state.LastError == "" {
		t.Fatalf("unexpected failure lifecycle state: %+v", state)
	}
}

func TestPersistentProcessPluginUsesLocalIPCTransport(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("uses a Unix socket endpoint")
	}
	root := t.TempDir()
	endpoint := filepath.Join("/tmp", "xallet-persistent-"+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(time.Now().UnixNano(), 10)+".sock")
	server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		if request.Operation == pluginprotocol.OperationHandshake {
			return pluginprotocol.NewHandshakeResponse(request, pluginprotocol.Descriptor{
				ID: "persistent", Version: "0.1.0", Protocol: pluginprotocol.Version,
				Kinds:        []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
				Capabilities: []string{string(pluginprotocol.CapabilityObserve)},
			})
		}
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "complete"})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(context.Background()) }()

	persistent := NewPersistentProcessPluginWithDescriptor("persistent", "unused", nil, nil, root, endpoint, pluginprotocol.Descriptor{
		ID: "persistent", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{string(pluginprotocol.CapabilityObserve)},
	})
	response, err := persistent.invoke(context.Background(), pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "persistent-1", Operation: pluginprotocol.OperationHandshake,
		Plugin: "persistent", Kind: pluginprotocol.KindOrganizer,
	}, nil)
	if err != nil || !response.OK || response.Plugin == nil {
		t.Fatalf("unexpected persistent IPC response: %+v err=%v", response, err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-serveDone; err != nil {
		t.Fatal(err)
	}
}

func TestProcessPluginForwardsSelectedBuilderIdentity(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("uses a Unix socket endpoint")
	}
	endpoint := filepath.Join("/tmp", "xallet-builder-"+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(time.Now().UnixNano(), 10)+".sock")
	server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		if request.Operation == pluginprotocol.OperationHandshake {
			return pluginprotocol.NewHandshakeResponse(request, pluginprotocol.Descriptor{
				ID: "builder-worker", Version: "0.1.0", Protocol: pluginprotocol.Version,
				Kinds:        []pluginprotocol.Kind{pluginprotocol.KindWorker},
				Capabilities: []string{string(pluginprotocol.CapabilityApply)},
				Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
			})
		}
		if request.BuilderPackageID != "package:toolchain/python" {
			return pluginprotocol.ErrorResponse(request, fmt.Errorf("unexpected Builder Package %q", request.BuilderPackageID))
		}
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "completed"})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(context.Background()) }()
	defer func() {
		_ = server.Close()
		_ = <-serveDone
	}()

	persistent := NewPersistentProcessPluginWithDescriptor("builder-worker", "unused", nil, nil, t.TempDir(), endpoint, pluginprotocol.Descriptor{
		ID: "builder-worker", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Capabilities: []string{string(pluginprotocol.CapabilityApply)},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
	})
	result, err := persistent.Invoke(context.Background(), PluginInvocation{
		Operation: pluginprotocol.OperationApply, Kind: pluginprotocol.KindWorker,
		PackageID: "builder-worker", NodeID: "node:local", WorkerID: "worker:builder",
		BuilderPackageID: "package:toolchain/python", Load: Manifest{ID: "load:builder-worker"}, Driver: &Driver{},
	})
	if err != nil || result.Status != "completed" {
		t.Fatalf("selected Builder identity did not cross persistent IPC: result=%+v err=%v", result, err)
	}
}

func TestProcessPluginRejectsHandshakeIdentityAndCapability(t *testing.T) {
	root := t.TempDir()
	wrongIdentity := filepath.Join(root, "wrong-identity.sh")
	if err := os.WriteFile(wrongIdentity, []byte(`#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | awk -F'"requestId":"' '{print $2}' | awk -F'"' '{print $1}')
printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"other\",\"version\":\"0.1.0\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"virtualizer\"],\"capabilities\":[\"apply\"]}}"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	identityPlugin := NewProcessPlugin("expected", wrongIdentity, nil, nil, root)
	if err := identityPlugin.Start(context.Background()); err == nil {
		t.Fatal("expected a plugin with the wrong handshake identity to be rejected")
	}

	capabilityScript := filepath.Join(root, "capability.sh")
	if err := os.WriteFile(capabilityScript, []byte(`#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | awk -F'"requestId":"' '{print $2}' | awk -F'"' '{print $1}')
printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"limited\",\"version\":\"0.1.0\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"virtualizer\"],\"capabilities\":[\"apply\"]}}"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	capabilityPlugin := NewProcessPlugin("limited", capabilityScript, nil, nil, root)
	if err := capabilityPlugin.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := capabilityPlugin.Invoke(context.Background(), PluginInvocation{
		Operation: pluginprotocol.OperationObserve, Kind: pluginprotocol.KindVirtualizer, PackageID: "package:limited",
	}); err == nil {
		t.Fatal("expected an operation without an advertised capability to be rejected")
	}
}

func TestProcessPluginRejectsMalformedUnsupportedAndTimedOutResponses(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name    string
		body    string
		context func() (context.Context, context.CancelFunc)
	}{
		{name: "malformed", body: "#!/bin/sh\nprintf '%s\\n' 'not-json'\n", context: func() (context.Context, context.CancelFunc) {
			return context.WithCancel(context.Background())
		}},
		{name: "unsupported-version", body: "#!/bin/sh\nprintf '%s\\n' '{\"protocol\":\"xallet.plugin.v0\",\"requestId\":\"handshake\",\"ok\":true}'\n", context: func() (context.Context, context.CancelFunc) {
			return context.WithCancel(context.Background())
		}},
		{name: "timeout", body: "#!/bin/sh\nsleep 1\n", context: func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 25*time.Millisecond)
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			script := filepath.Join(root, testCase.name+".sh")
			if err := os.WriteFile(script, []byte(testCase.body), 0o700); err != nil {
				t.Fatal(err)
			}
			plugin := NewProcessPlugin(testCase.name, script, nil, nil, root)
			ctx, cancel := testCase.context()
			defer cancel()
			if err := plugin.Start(ctx); err == nil {
				t.Fatal("expected plugin startup to fail")
			}
			if state := plugin.LifecycleState(); state.Status != PluginStatusFailed || state.FailureCount != 1 {
				t.Fatalf("unexpected failure state: %+v", state)
			}
		})
	}
}
