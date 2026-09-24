package httpbinding

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	host "github.com/akive/xallet/backend/extensions/host"
	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	extension "github.com/akive/xallet/backend/protocol/extension"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func TestHelperProcessHTTP(t *testing.T) {
	if os.Getenv("XALLET_HTTP_EXTENSION_HELPER") != "1" {
		return
	}
	server, err := transportipc.NewExtensionServer(os.Getenv("XALLET_EXTENSION_IPC_ENDPOINT"), func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
		if request.Operation == extension.IPCHandshake {
			return extension.IPCResponse{OK: true, Descriptor: descriptor("external-http", extension.ModeProcessIPC)}
		}
		if request.Operation == extension.IPCInvoke {
			var incoming interfaceprotocol.Request
			_ = json.Unmarshal(request.Invocation.Payload, &incoming)
			payload, _ := json.Marshal(interfaceprotocol.Response{Protocol: interfaceprotocol.Version, RequestID: incoming.RequestID, Status: http.StatusOK, Body: []byte("external")})
			return extension.IPCResponse{OK: true, Payload: payload}
		}
		return extension.IPCResponse{OK: true}
	})
	if err != nil {
		os.Exit(2)
	}
	defer server.Close()
	_ = server.Serve(context.Background())
}

func TestProcessHTTPFactoryServesBoundedExternalResponse(t *testing.T) {
	endpoint := fmt.Sprintf("/tmp/xallet-http-extension-%d.sock", os.Getpid())
	factory, err := NewProcessWithEnvironment(descriptor("external-http", extension.ModeProcessIPC), os.Args[0], []string{"-test.run=TestHelperProcessHTTP"}, endpoint, "/external", map[string]string{"XALLET_HTTP_EXTENSION_HELPER": "1"})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := factory.Activate(context.Background(), host.Instance{ID: "extension-1", Generation: 1, Selection: extension.Selection{ImplementationID: "external-http", ContributionID: ContributionID, ContractVersion: extension.Version, Mode: extension.ModeProcessIPC, Required: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Stop(context.Background())
	binding := runtime.(interface{ Plugin() httpinterface.Plugin })
	routes := binding.Plugin().Routes(nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/external/test", nil))
	if response.Code != http.StatusOK || response.Body.String() != "external" {
		t.Fatalf("response %d %q", response.Code, response.Body.String())
	}
}
