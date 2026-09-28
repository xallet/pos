package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// DisplayOperationRequest is the transport-neutral display operation passed
// across the Interface Package boundary. Display implementations own the
// native surface, viewer, and recording types; this boundary only owns route
// shape and bounded request bytes.
type DisplayOperationRequest struct {
	Resource    string
	Action      string
	ID          string
	SubID       string
	Artifact    bool
	ViewerToken string
	Body        json.RawMessage
}

type DisplaySource interface {
	ExecuteDisplay(context.Context, DisplayOperationRequest) (InterfaceResponse, error)
}

func NewDisplayHandler(source DisplaySource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "display source unavailable", http.StatusServiceUnavailable)
			return
		}
		request, bodyRequired, ok := parseDisplayRequest(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if bodyRequired {
			var bodyOK bool
			request.Body, bodyOK = readDisplayBody(w, r, 512*1024)
			if !bodyOK {
				return
			}
		}
		response, err := source.ExecuteDisplay(r.Context(), request)
		writeInterfaceResponse(w, r, response, err)
	})
}

func parseDisplayRequest(r *http.Request) (DisplayOperationRequest, bool, bool) {
	path := r.URL.Path
	request := DisplayOperationRequest{ViewerToken: displayViewerToken(r)}
	switch {
	case path == "/api/display/capabilities" && r.Method == http.MethodGet:
		request.Resource, request.Action = "capabilities", "get"
	case path == "/api/display/surfaces" && r.Method == http.MethodPost:
		request.Resource, request.Action = "surfaces", "create"
	case strings.HasPrefix(path, "/api/display/surfaces/"):
		parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/display/surfaces/"), "/"), "/")
		if len(parts) == 1 && parts[0] != "" && r.Method == http.MethodDelete {
			request.Resource, request.Action, request.ID = "surfaces", "delete", parts[0]
		} else if len(parts) == 2 && parts[0] != "" && parts[1] == "capture" && r.Method == http.MethodGet {
			request.Resource, request.Action, request.ID = "surfaces", "capture", parts[0]
			request.Artifact = r.URL.Query().Get("artifact") == "true"
		} else if len(parts) == 2 && parts[0] != "" && parts[1] == "input" && r.Method == http.MethodPost {
			request.Resource, request.Action, request.ID = "surfaces", "input", parts[0]
		} else if len(parts) == 2 && parts[0] != "" && parts[1] == "recordings" && r.Method == http.MethodPost {
			request.Resource, request.Action, request.ID = "surfaces", "start-recording", parts[0]
		} else if len(parts) == 3 && parts[0] != "" && parts[1] == "recordings" && parts[2] != "" && r.Method == http.MethodDelete {
			request.Resource, request.Action, request.ID, request.SubID = "surfaces", "stop-recording", parts[0], parts[2]
		} else {
			return request, false, false
		}
	case strings.HasPrefix(path, "/api/display/artifacts/"):
		id := strings.Trim(strings.TrimPrefix(path, "/api/display/artifacts/"), "/")
		if id == "" || strings.Contains(id, "/") || (r.Method != http.MethodGet && r.Method != http.MethodDelete) {
			return request, false, false
		}
		request.Resource, request.ID = "artifacts", id
		if r.Method == http.MethodGet {
			request.Action = "get"
		} else {
			request.Action = "delete"
		}
	case path == "/api/display/viewers" && r.Method == http.MethodPost:
		request.Resource, request.Action = "viewers", "create"
	case strings.HasPrefix(path, "/api/display/viewers/"):
		parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/display/viewers/"), "/"), "/")
		if len(parts) == 1 && parts[0] != "" && r.Method == http.MethodGet {
			request.Resource, request.Action, request.ID = "viewers", "get", parts[0]
		} else if len(parts) == 1 && parts[0] != "" && r.Method == http.MethodDelete {
			request.Resource, request.Action, request.ID = "viewers", "delete", parts[0]
		} else if len(parts) == 2 && parts[0] != "" && parts[1] == "signaling" && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
			request.Resource, request.Action, request.ID = "viewers", "get-signaling", parts[0]
			if r.Method == http.MethodPost {
				request.Action = "send-signaling"
			}
		} else {
			return request, false, false
		}
	case path == "/api/display/sessions" && r.Method == http.MethodPost:
		request.Resource, request.Action = "sessions", "create"
	case strings.HasPrefix(path, "/api/display/sessions/"):
		id := strings.Trim(strings.TrimPrefix(path, "/api/display/sessions/"), "/")
		if id == "" || strings.Contains(id, "/") || (r.Method != http.MethodGet && r.Method != http.MethodDelete) {
			return request, false, false
		}
		request.Resource, request.ID = "sessions", id
		if r.Method == http.MethodGet {
			request.Action = "get"
		} else {
			request.Action = "delete"
		}
	default:
		return request, false, false
	}
	bodyRequired := r.Method == http.MethodPost && request.Action != "capture"
	return request, bodyRequired, true
}

func readDisplayBody(w http.ResponseWriter, r *http.Request, limit int64) (json.RawMessage, bool) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	var body json.RawMessage
	if err := decoder.Decode(&body); err != nil || len(body) == 0 || string(body) == "null" {
		http.Error(w, "invalid display request", http.StatusBadRequest)
		return nil, false
	}
	return body, true
}

func displayViewerToken(r *http.Request) string {
	if token := strings.TrimSpace(r.Header.Get("X-Xallet-Viewer-Token")); token != "" {
		return token
	}
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authorization), "bearer ") {
		return strings.TrimSpace(authorization[len("bearer "):])
	}
	return ""
}
