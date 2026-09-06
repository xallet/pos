package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pocketSubresourceSourceStub struct{}

func (pocketSubresourceSourceStub) ListPocketLoads(context.Context, PocketSubresourceRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"loads":[]}`)}, nil
}
func (pocketSubresourceSourceStub) ListPocketItems(context.Context, PocketSubresourceRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"items":[]}`)}, nil
}
func (pocketSubresourceSourceStub) GetPocketItem(_ context.Context, request PocketSubresourceRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"itemId":"` + request.ItemID + `"}`)}, nil
}

func TestPocketSubresourceHandlerOwnsReadRoutes(t *testing.T) {
	loads := httptest.NewRecorder()
	NewPocketSubresourceHandler(pocketSubresourceSourceStub{}, "loads").ServeHTTP(loads, httptest.NewRequest(http.MethodGet, "/api/pockets/pocket-one/loads", nil))
	if loads.Code != http.StatusOK || !strings.Contains(loads.Body.String(), `"loads"`) {
		t.Fatalf("loads: %d %s", loads.Code, loads.Body.String())
	}
	item := httptest.NewRecorder()
	NewPocketSubresourceHandler(pocketSubresourceSourceStub{}, "item").ServeHTTP(item, httptest.NewRequest(http.MethodGet, "/api/pockets/pocket-one/items/item-one", nil))
	if item.Code != http.StatusOK || !strings.Contains(item.Body.String(), `"itemId":"item-one"`) {
		t.Fatalf("item: %d %s", item.Code, item.Body.String())
	}
}
