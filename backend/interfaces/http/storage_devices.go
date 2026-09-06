package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type StorageDeviceRequest struct {
	Resource string
	Action   string
	ID       string
	Name     string
	Body     json.RawMessage
}

type StorageDeviceSource interface {
	ExecuteStorageDevice(context.Context, StorageDeviceRequest) (InterfaceResponse, error)
}

func NewStorageDeviceHandler(source StorageDeviceSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "storage device source unavailable", http.StatusServiceUnavailable)
			return
		}
		resource, path, ok := storageDevicePath(r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		request, bodyRequired, ok := parseStorageDeviceRequest(resource, path, r.Method)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if bodyRequired {
			var bodyOK bool
			request.Body, bodyOK = readInterfaceBody(w, r)
			if !bodyOK {
				return
			}
		}
		response, err := source.ExecuteStorageDevice(r.Context(), request)
		writeInterfaceResponse(w, r, response, err)
	})
}

func storageDevicePath(path string) (string, string, bool) {
	for _, resource := range []string{"disks", "drives"} {
		prefix := "/api/" + resource
		if path == prefix || path == prefix+"/" {
			return resource, "", true
		}
		if strings.HasPrefix(path, prefix+"/") {
			return resource, strings.Trim(strings.TrimPrefix(path, prefix+"/"), "/"), true
		}
	}
	return "", "", false
}

func parseStorageDeviceRequest(resource, path, method string) (StorageDeviceRequest, bool, bool) {
	request := StorageDeviceRequest{Resource: resource}
	if path == "" {
		if resource == "disks" && method == http.MethodGet {
			request.Action = "list"
			return request, false, true
		}
		if resource == "disks" && method == http.MethodPost {
			request.Action = "create"
			return request, true, true
		}
		if resource == "drives" && method == http.MethodGet {
			request.Action = "list"
			return request, false, true
		}
		if resource == "drives" && method == http.MethodPost {
			request.Action = "create"
			return request, true, true
		}
		return request, false, false
	}
	parts := strings.Split(path, "/")
	if parts[0] == "" {
		return request, false, false
	}
	request.ID = parts[0]
	if len(parts) == 1 {
		if method == http.MethodGet {
			request.Action = "get"
			return request, false, true
		}
		if method == http.MethodDelete {
			request.Action = "delete"
			return request, false, true
		}
		return request, false, false
	}
	if resource != "disks" {
		return request, false, false
	}
	switch parts[1] {
	case "snapshots":
		if len(parts) == 2 && method == http.MethodGet {
			request.Action = "list-snapshots"
			return request, false, true
		}
		if len(parts) == 2 && method == http.MethodPost {
			request.Action = "create-snapshot"
			return request, true, true
		}
		if len(parts) == 3 && parts[2] != "" && method == http.MethodPost {
			request.Action, request.Name = "restore-snapshot", parts[2]
			return request, false, true
		}
	case "attach", "detach", "resize":
		if len(parts) == 2 && method == http.MethodPost {
			request.Action = parts[1]
			return request, true, true
		}
	case "mount":
		if len(parts) == 2 && method == http.MethodPost {
			request.Action = "mount"
			return request, true, true
		}
	case "unmount":
		if len(parts) == 2 && method == http.MethodPost {
			request.Action = "unmount"
			return request, false, true
		}
	}
	return request, false, false
}
