package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type storageDeviceSourceStub struct{}

func (storageDeviceSourceStub) ExecuteStorageDevice(_ context.Context, request StorageDeviceRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"action":"` + request.Action + `"}`)}, nil
}

func TestStorageDeviceHandlerOwnsDiskAndDriveRoutes(t *testing.T) {
	handler := NewStorageDeviceHandler(storageDeviceSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
	}{
		{http.MethodGet, "/api/disks", "", "list"},
		{http.MethodPost, "/api/disks", `{}`, "create"},
		{http.MethodGet, "/api/disks/disk:one", "", "get"},
		{http.MethodPost, "/api/disks/disk:one/snapshots", `{}`, "create-snapshot"},
		{http.MethodPost, "/api/disks/disk:one/snapshots/snapshot:one", "", "restore-snapshot"},
		{http.MethodPost, "/api/disks/disk:one/attach", `{}`, "attach"},
		{http.MethodPost, "/api/disks/disk:one/unmount", "", "unmount"},
		{http.MethodGet, "/api/drives", "", "list"},
		{http.MethodDelete, "/api/drives/drive:one", "", "delete"},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"action":"`+test.want+`"`) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
