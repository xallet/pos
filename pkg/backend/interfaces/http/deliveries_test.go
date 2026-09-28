package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type deliverySourceStub struct{}

func (deliverySourceStub) response(value string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(value)}, nil
}
func (stub deliverySourceStub) ListDeliveries(context.Context) (InterfaceResponse, error) {
	return stub.response(`{"deliveries":[]}`)
}
func (stub deliverySourceStub) GetDelivery(context.Context, string) (InterfaceResponse, error) {
	return stub.response(`{"id":"delivery:one"}`)
}
func (stub deliverySourceStub) ApproveDelivery(context.Context, string) (InterfaceResponse, error) {
	return stub.response(`{"id":"delivery:one","status":"approved"}`)
}
func (stub deliverySourceStub) RejectDelivery(context.Context, string) (InterfaceResponse, error) {
	return stub.response(`{"id":"delivery:one","status":"rejected"}`)
}
func (stub deliverySourceStub) RetryDelivery(context.Context, string) (InterfaceResponse, error) {
	return stub.response(`{"id":"delivery:one","status":"pending"}`)
}

func TestDeliveriesHandlerOwnsCollectionDetailAndActions(t *testing.T) {
	handler := NewDeliveriesHandler(deliverySourceStub{})
	for _, test := range []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/api/deliveries", `"deliveries"`},
		{http.MethodGet, "/api/deliveries/delivery:one", `"delivery:one"`},
		{http.MethodPost, "/api/deliveries/delivery:one/approve", `"approved"`},
		{http.MethodPost, "/api/deliveries/delivery:one/reject", `"rejected"`},
		{http.MethodPost, "/api/deliveries/delivery:one/retry", `"pending"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
		if response.Code >= 400 || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
