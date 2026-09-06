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
