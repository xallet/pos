package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type volumeSourceStub struct{}

func (volumeSourceStub) ListVolumes(context.Context, string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"volumes":[]}`)}, nil
}
func (volumeSourceStub) ExecuteVolume(_ context.Context, request VolumeOperationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"action":"` + request.Action + `"}`)}, nil
}

func TestVolumeHandlerOwnsVolumeAndSnapshotRoutes(t *testing.T) {
	handler := NewVolumeHandler(volumeSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/api/volumes", `"volumes"`},
		{http.MethodGet, "/api/volumes/volume:one", `"get"`},
		{http.MethodPost, "/api/volumes/volume:one/snapshots", `"create-snapshot"`},
		{http.MethodPost, "/api/volumes/volume:one/snapshots/snapshot:one/handoffs/handoff:one/receipt", `"confirm-handoff"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(`{}`)))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}

func TestVolumeHandoffTransportExposesOnlySignedCallbackShapes(t *testing.T) {
	const prefix = "/rpc/xallet.storage.v1/volumes"
	handler := NewVolumeHandoffTransportHandler(prefix, volumeSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		code   int
		want   string
	}{
		{http.MethodPost, prefix + "/volume:one/snapshots/snapshot:one/handoffs/handoff:one/receipt", http.StatusOK, `"confirm-handoff"`},
		{http.MethodPost, prefix + "/volume:one/snapshots/snapshot:one/handoffs/handoff:one/attestations", http.StatusOK, `"attest-handoff"`},
		{http.MethodGet, prefix + "/volume:one", http.StatusMethodNotAllowed, ""},
		{http.MethodPost, prefix + "/volume:one/snapshots", http.StatusNotFound, ""},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(`{}`)))
		if response.Code != test.code || (test.want != "" && !strings.Contains(response.Body.String(), test.want)) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
