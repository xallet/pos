package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
)

func TestProcessPluginForwardsSafeHTTPRequestAndResponse(t *testing.T) {
	plugin := NewProcessPlugin(Descriptor{ID: "test-interface", Version: "1.0.0", Prefix: "/v1"}, func(_ context.Context, request interfaceprotocol.Request) (interfaceprotocol.Response, error) {
		if request.Path != "/v1/status" || request.Query != "detail=full" || request.Method != http.MethodGet {
			t.Fatalf("unexpected Interface request: %#v", request)
		}
		if request.Headers["Authorization"] != nil || request.Headers["Cookie"] != nil {
			t.Fatalf("sensitive headers crossed process boundary: %#v", request.Headers)
		}
		return interfaceprotocol.NewResponse(request, http.StatusOK, map[string][]string{"Content-Type": {"application/json"}}, []byte(`{"ok":true}`)), nil
	})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/status?detail=full", nil)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Cookie", "session=secret")
	plugin.Routes(nil)[0].Handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Body.String() != `{"ok":true}` || recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("unexpected proxied Interface response: %d %s %#v", recorder.Code, recorder.Body.String(), recorder.Header())
	}
}

func TestProcessPluginRequiresPrefixAndInvoker(t *testing.T) {
	if routes := NewProcessPlugin(Descriptor{ID: "missing-prefix", Version: "1.0.0"}, nil).Routes(nil); routes != nil {
		t.Fatalf("expected no routes without a prefix or invoker: %#v", routes)
	}
}
