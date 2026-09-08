package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func TestProcessInterfacePluginUsesVersionedPackageIPC(t *testing.T) {
	endpoint := filepath.Join("/tmp", "xallet-interface-"+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(time.Now().UnixNano(), 10)+".sock")
	server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		if request.Operation == pluginprotocol.OperationHandshake {
			return pluginprotocol.NewHandshakeResponse(request, pluginprotocol.Descriptor{
				ID: "test-interface", Version: "1.0.0", Protocol: pluginprotocol.Version,
				Kinds:        []pluginprotocol.Kind{pluginprotocol.KindInterface},
				Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceInterface},
				Capabilities: []string{pluginprotocol.CapabilityInterfaceHTTP},
			})
		}
		var incoming interfaceprotocol.Request
		if err := json.Unmarshal(request.Intent, &incoming); err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		response := interfaceprotocol.NewResponse(incoming, http.StatusOK, nil, []byte("external interface"))
		payload, _ := json.Marshal(response)
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Payload: payload, Status: "ok"})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(context.Background()) }()
	defer func() {
		_ = server.Close()
		<-serveDone
	}()

	process := NewPersistentProcessPluginWithDescriptor("test-interface", "unused", nil, nil, t.TempDir(), endpoint, pluginprotocol.Descriptor{
		ID: "test-interface", Version: "1.0.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindInterface},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceInterface},
		Capabilities: []string{pluginprotocol.CapabilityInterfaceHTTP},
	})
	selected, err := newProcessInterfacePlugin(PluginManifest{
		ID: "test-interface", Version: "1.0.0", Kinds: []pluginprotocol.Kind{pluginprotocol.KindInterface},
		Config: json.RawMessage(`{"prefix":"/external"}`),
	}, process)
	if err != nil {
		t.Fatal(err)
	}
	routes := selected.Routes(nil)
	if len(routes) != 1 || routes[0].Pattern != "/external/" {
		t.Fatalf("unexpected external Interface route: %#v", routes)
	}
	recorder := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/external/status", strings.NewReader("")))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "external interface" {
		t.Fatalf("unexpected external Interface response: %d %s", recorder.Code, recorder.Body.String())
	}
}
