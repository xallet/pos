package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type linkCommandSourceStub struct{}

func (linkCommandSourceStub) PollLinkCommands(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"commands":[]}`)}, nil
}
func (linkCommandSourceStub) CompleteLinkCommand(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"ok":true}`)}, nil
}

func TestLinkCommandHandlerOwnsPollAndResultRoutes(t *testing.T) {
	handler := NewLinkCommandHandler(linkCommandSourceStub{})
	for _, test := range []struct {
		path string
		want string
	}{
		{"/api/link/commands/poll", `"commands"`},
		{"/api/link/commands/results", `"ok"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(`{}`)))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s: %d %s", test.path, response.Code, response.Body.String())
		}
	}
}

func TestLinkCommandTransportUsesVersionedNamespace(t *testing.T) {
	const prefix = "/rpc/xallet.link.v1/commands"
	handler := NewLinkCommandTransportHandler(prefix, linkCommandSourceStub{})
	for _, path := range []string{prefix + "/poll", prefix + "/results"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`)))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body.String())
		}
	}
}
