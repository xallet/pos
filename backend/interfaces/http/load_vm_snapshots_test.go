package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadVMSnapshotSourceStub struct{}

func (loadVMSnapshotSourceStub) ListVMSnapshots(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + id + `","snapshots":[]}`)}, nil
}

func (loadVMSnapshotSourceStub) CreateVMSnapshot(_ context.Context, request LoadVMSnapshotRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + request.ID + `"}`), Status: http.StatusCreated}, nil
}

func (loadVMSnapshotSourceStub) RestoreVMSnapshot(_ context.Context, request LoadVMSnapshotRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + request.ID + `","snapshot":"` + request.Snapshot + `"}`)}, nil
}

func TestLoadVMSnapshotHandlerDispatchesActions(t *testing.T) {
	handler := NewLoadVMSnapshotHandler(loadVMSnapshotSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
		status int
	}{
		{http.MethodGet, "/api/loads/load-one/vm-snapshots", "", `"snapshots":[]`, http.StatusOK},
		{http.MethodPost, "/api/loads/load-one/vm-snapshots", `{"name":"before"}`, `"loadId":"load-one"`, http.StatusCreated},
		{http.MethodPost, "/api/loads/load-one/vm-snapshots/before", "", `"snapshot":"before"`, http.StatusOK},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.want) {
			t.Fatalf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
