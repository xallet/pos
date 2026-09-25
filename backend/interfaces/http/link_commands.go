package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// LinkCommandSource is the narrow signed-command facade for Link peers. The
// Interface Package owns endpoint and method selection; the kernel validates
// node trust, binding, signatures, expiry, and Load state.
type LinkCommandSource interface {
	PollLinkCommands(context.Context, json.RawMessage) (InterfaceResponse, error)
	CompleteLinkCommand(context.Context, json.RawMessage) (InterfaceResponse, error)
}

func NewLinkCommandHandler(source LinkCommandSource) http.Handler {
	return newLinkCommandHandler("/api/link/commands", source)
}

// NewLinkCommandTransportHandler exposes the signed Link command queue under
// a versioned transport namespace rather than the retired public API.
func NewLinkCommandTransportHandler(prefix string, source LinkCommandSource) http.Handler {
	return newLinkCommandHandler(prefix, source)
}

func newLinkCommandHandler(prefix string, source LinkCommandSource) http.Handler {
	prefix = strings.TrimRight(prefix, "/")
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
		case prefix + "/poll":
			response, err = source.PollLinkCommands(r.Context(), body)
		case prefix + "/results":
			response, err = source.CompleteLinkCommand(r.Context(), body)
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}
