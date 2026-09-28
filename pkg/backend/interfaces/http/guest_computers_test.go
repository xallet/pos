package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type guestComputerSourceStub struct{}

func (guestComputerSourceStub) CreateGuestEnrollment(_ context.Context, request GuestComputerRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"` + request.Action + `"}`), Status: http.StatusCreated}, nil
}
func (guestComputerSourceStub) AcceptGuestInventory(_ context.Context, request GuestComputerRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"guestId":"` + request.GuestID + `"}`), Status: http.StatusAccepted}, nil
}
func (guestComputerSourceStub) BindGuestComputer(_ context.Context, request GuestComputerRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"guestId":"` + request.GuestID + `"}`)}, nil
}
func (guestComputerSourceStub) ResolveGuestOCI(_ context.Context, request GuestComputerRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"engineId":"` + request.EngineID + `"}`)}, nil
}

func TestGuestComputerHandlerDispatchesLifecycleRoutes(t *testing.T) {
	handler := NewGuestComputerHandler(guestComputerSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
		status int
	}{
		{http.MethodPost, "/api/nodes/node-one/computer/guests/guest-one/enrollment", `{}`, `"action":"enrollment"`, http.StatusCreated},
		{http.MethodPost, "/api/nodes/node-one/computer/guests/guest-one/inventory", `{}`, `"guestId":"guest-one"`, http.StatusAccepted},
		{http.MethodPost, "/api/nodes/node-one/computer/guests/guest-one/bind", `{}`, `"guestId":"guest-one"`, http.StatusOK},
		{http.MethodGet, "/api/nodes/node-one/computer/guests/guest-one/oci/docker", "", `"engineId":"docker"`, http.StatusOK},
		{http.MethodPost, "/api/nodes/node-one/computer/guests/" + url.PathEscape("computer:guest/guest-vm") + "/inventory", `{}`, `"guestId":"computer:guest/guest-vm"`, http.StatusAccepted},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.want) {
			t.Fatalf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}

func TestGuestInventoryTransportExposesOnlyInventoryAdmission(t *testing.T) {
	const prefix = "/rpc/xallet.peer.v1/guest-inventories"
	handler := NewGuestInventoryTransportHandler(prefix, guestComputerSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, prefix+"/node-one/"+url.PathEscape("computer:guest/guest-vm"), strings.NewReader(`{}`)))
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"guestId":"computer:guest/guest-vm"`) {
		t.Fatalf("inventory: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, prefix+"/node-one/guest-one", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unexpected method status: %d", response.Code)
	}
}
