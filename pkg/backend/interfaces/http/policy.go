package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type GrantSource interface {
	ListGrants(context.Context) (InterfaceResponse, error)
	CreateGrant(context.Context, json.RawMessage) (InterfaceResponse, error)
	PatchGrant(context.Context, string, json.RawMessage) (InterfaceResponse, error)
}

type RouteSource interface {
	ListRoutes(context.Context) (InterfaceResponse, error)
	CreateRoute(context.Context, json.RawMessage) (InterfaceResponse, error)
	PatchRoute(context.Context, string, json.RawMessage) (InterfaceResponse, error)
}

func NewGrantsHandler(source GrantSource) http.Handler {
	return NewPolicyCollectionHandler("/api/grants", source == nil, func(r *http.Request, path string, body json.RawMessage) (InterfaceResponse, error) {
		if source == nil {
			return InterfaceResponse{}, nil
		}
		if path == "" || path == "/" {
			switch r.Method {
			case http.MethodGet:
				return source.ListGrants(r.Context())
			case http.MethodPost:
				return source.CreateGrant(r.Context(), body)
			}
			return InterfaceResponse{Status: http.StatusMethodNotAllowed}, nil
		}
		if strings.Contains(strings.Trim(path, "/"), "/") || r.Method != http.MethodPatch {
			return InterfaceResponse{Status: http.StatusNotFound}, nil
		}
		return source.PatchGrant(r.Context(), strings.Trim(path, "/"), body)
	})
}

func NewRoutesHandler(source RouteSource) http.Handler {
	return NewPolicyCollectionHandler("/api/routes", source == nil, func(r *http.Request, path string, body json.RawMessage) (InterfaceResponse, error) {
		if source == nil {
			return InterfaceResponse{}, nil
		}
		if path == "" || path == "/" {
			switch r.Method {
			case http.MethodGet:
				return source.ListRoutes(r.Context())
			case http.MethodPost:
				return source.CreateRoute(r.Context(), body)
			}
			return InterfaceResponse{Status: http.StatusMethodNotAllowed}, nil
		}
		if strings.Contains(strings.Trim(path, "/"), "/") || r.Method != http.MethodPatch {
			return InterfaceResponse{Status: http.StatusNotFound}, nil
		}
		return source.PatchRoute(r.Context(), strings.Trim(path, "/"), body)
	})
}

func NewPolicyCollectionHandler(prefix string, unavailable bool, dispatch func(*http.Request, string, json.RawMessage) (InterfaceResponse, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, prefix)
		if path != "" && path != "/" && !strings.HasPrefix(path, "/") {
			http.NotFound(w, r)
			return
		}
		if unavailable {
			http.Error(w, "policy source unavailable", http.StatusServiceUnavailable)
			return
		}
		var body json.RawMessage
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			var ok bool
			body, ok = readInterfaceBody(w, r)
			if !ok {
				return
			}
		}
		response, err := dispatch(r, path, body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if response.Status == http.StatusMethodNotAllowed {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if response.Status == http.StatusNotFound {
			http.NotFound(w, r)
			return
		}
		status := response.Status
		if status == 0 {
			status = http.StatusOK
		}
		writeRawJSON(w, response.Payload, status)
	})
}
