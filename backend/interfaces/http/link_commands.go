package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
)

// LinkCommandSource is the narrow signed-command facade for Link peers. The
// Interface Package owns endpoint and method selection; the kernel validates
// node trust, binding, signatures, expiry, and Load state.
type LinkCommandSource interface {
	PollLinkCommands(context.Context, json.RawMessage) (InterfaceResponse, error)
	CompleteLinkCommand(context.Context, json.RawMessage) (InterfaceResponse, error)
}

func NewLinkCommandHandler(source LinkCommandSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Link command source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, ok := readInterfaceBody(w, r)
		if !ok {
			return
		}
		var response InterfaceResponse
		var err error
		switch r.URL.Path {
		case "/api/link/commands/poll":
			response, err = source.PollLinkCommands(r.Context(), body)
		case "/api/link/commands/results":
			response, err = source.CompleteLinkCommand(r.Context(), body)
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}
