package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type ScopedAuthorizationRequest struct {
	Scope      string
	SubjectID  string
	ApprovalID string
	Decision   string
	Body       json.RawMessage
}

type ScopedAuthorizationSource interface {
	ListScopedGrants(context.Context, ScopedAuthorizationRequest) (InterfaceResponse, error)
	CreateScopedGrant(context.Context, ScopedAuthorizationRequest) (InterfaceResponse, error)
	ListScopedApprovals(context.Context, ScopedAuthorizationRequest) (InterfaceResponse, error)
	DecideScopedApproval(context.Context, ScopedAuthorizationRequest) (InterfaceResponse, error)
}

func NewScopedAuthorizationHandler(source ScopedAuthorizationSource, scope string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "authorization source unavailable", http.StatusServiceUnavailable)
			return
		}
		prefix := "/api/" + scope + "s/"
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
		parts := strings.Split(path, "/")
		if len(parts) < 2 || parts[0] == "" || (parts[1] != "grants" && parts[1] != "approvals") {
			http.NotFound(w, r)
			return
		}
		request := ScopedAuthorizationRequest{Scope: scope, SubjectID: parts[0]}
		if parts[1] == "grants" {
			if len(parts) != 2 {
				http.NotFound(w, r)
				return
			}
			var response InterfaceResponse
			var err error
			switch r.Method {
			case http.MethodGet:
				response, err = source.ListScopedGrants(r.Context(), request)
			case http.MethodPost:
				request.Body, _ = readInterfaceBody(w, r)
				if request.Body == nil {
					return
				}
				response, err = source.CreateScopedGrant(r.Context(), request)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if len(parts) == 2 && r.Method == http.MethodGet {
			response, err := source.ListScopedApprovals(r.Context(), request)
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if len(parts) != 4 || parts[2] == "" || (parts[3] != "approve" && parts[3] != "reject") || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		request.ApprovalID = parts[2]
		request.Decision = parts[3]
		request.Body, _ = readInterfaceBody(w, r)
		if request.Body == nil {
			return
		}
		response, err := source.DecideScopedApproval(r.Context(), request)
		writeInterfaceResponse(w, r, response, err)
	})
}
