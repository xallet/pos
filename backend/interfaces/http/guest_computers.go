package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

type GuestComputerRequest struct {
	NodeID   string
	GuestID  string
	EngineID string
	Action   string
	Body     json.RawMessage
}

type GuestComputerSource interface {
	CreateGuestEnrollment(context.Context, GuestComputerRequest) (InterfaceResponse, error)
	AcceptGuestInventory(context.Context, GuestComputerRequest) (InterfaceResponse, error)
	BindGuestComputer(context.Context, GuestComputerRequest) (InterfaceResponse, error)
	ResolveGuestOCI(context.Context, GuestComputerRequest) (InterfaceResponse, error)
}

func NewGuestComputerHandler(source GuestComputerSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "guest Computer source unavailable", http.StatusServiceUnavailable)
			return
		}
		prefix := "/api/nodes/"
		path := strings.Trim(strings.TrimPrefix(r.URL.EscapedPath(), prefix), "/")
		parts := strings.Split(path, "/")
		for index, part := range parts {
			decoded, err := url.PathUnescape(part)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			parts[index] = decoded
		}
		if len(parts) < 5 || parts[0] == "" || parts[1] != "computer" || parts[2] != "guests" {
			http.NotFound(w, r)
			return
		}
		request := GuestComputerRequest{NodeID: parts[0]}
		var action string
		switch {
		case len(parts) >= 5 && (parts[len(parts)-1] == "enrollment" || parts[len(parts)-1] == "inventory" || parts[len(parts)-1] == "bind"):
			action = parts[len(parts)-1]
			request.GuestID = strings.Join(parts[3:len(parts)-1], "/")
		case len(parts) >= 6 && parts[len(parts)-2] == "oci" && parts[len(parts)-1] != "":
			action = "oci"
			request.GuestID = strings.Join(parts[3:len(parts)-2], "/")
			request.EngineID = parts[len(parts)-1]
		default:
			http.NotFound(w, r)
			return
		}
		if request.GuestID == "" {
			http.NotFound(w, r)
			return
		}
		request.Action = action
		var response InterfaceResponse
		var err error
		switch {
		case action == "enrollment" && r.Method == http.MethodPost:
			request.Body, _ = readInterfaceBody(w, r)
			if request.Body == nil {
				return
			}
			response, err = source.CreateGuestEnrollment(r.Context(), request)
		case action == "inventory" && r.Method == http.MethodPost:
			request.Body, _ = readInterfaceBody(w, r)
			if request.Body == nil {
				return
			}
			response, err = source.AcceptGuestInventory(r.Context(), request)
		case action == "bind" && r.Method == http.MethodPost:
			request.Body, _ = readInterfaceBody(w, r)
			if request.Body == nil {
				return
			}
			response, err = source.BindGuestComputer(r.Context(), request)
		case action == "oci" && r.Method == http.MethodGet:
			response, err = source.ResolveGuestOCI(r.Context(), request)
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}

// NewGuestInventoryTransportHandler accepts only a signed guest inventory
// report. Enrollment creation, binding, and runtime resolution remain product
// or Kernel SDK actions and are not exposed on this transport.
func NewGuestInventoryTransportHandler(prefix string, source GuestComputerSource) http.Handler {
	prefix = strings.TrimRight(prefix, "/") + "/"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "guest Computer source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		escapedPath := r.URL.EscapedPath()
		if !strings.HasPrefix(escapedPath, prefix) {
			http.NotFound(w, r)
			return
		}
		path := strings.Trim(strings.TrimPrefix(escapedPath, prefix), "/")
		parts := strings.Split(path, "/")
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		for index, part := range parts {
			decoded, err := url.PathUnescape(part)
			if err != nil || decoded == "" {
				http.NotFound(w, r)
				return
			}
			parts[index] = decoded
		}
		body, ok := readInterfaceBody(w, r)
		if !ok {
			return
		}
		response, err := source.AcceptGuestInventory(r.Context(), GuestComputerRequest{
			NodeID: parts[0], GuestID: parts[1], Action: "inventory", Body: body,
		})
		writeInterfaceResponse(w, r, response, err)
	})
}
