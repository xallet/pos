package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pocketItemActionSourceStub struct{}

func (pocketItemActionSourceStub) ApplyPocketItemAction(_ context.Context, request PocketItemActionRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"` + request.Action + `"}`)}, nil
}
func (pocketItemActionSourceStub) GetPocketItemOrganizer(_ context.Context, request PocketSubresourceRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"itemId":"` + request.ItemID + `"}`)}, nil
}
func (pocketItemActionSourceStub) DecidePocketItemOrganizer(_ context.Context, request PocketItemOrganizerRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"decision":"` + request.Decision + `"}`), Status: http.StatusAccepted}, nil
}

func TestPocketItemActionHandlerDispatchesActionsAndOrganizer(t *testing.T) {
	source := pocketItemActionSourceStub{}
	action := httptest.NewRecorder()
	NewPocketItemActionHandler(source, "actions").ServeHTTP(action, httptest.NewRequest(http.MethodPost, "/api/pockets/pocket-one/items/item-one/actions", strings.NewReader(`{"action":"invoke","use":"link"}`)))
	if action.Code != http.StatusOK || !strings.Contains(action.Body.String(), `"action":"invoke"`) {
		t.Fatalf("action: %d %s", action.Code, action.Body.String())
	}
	organizer := httptest.NewRecorder()
	NewPocketItemActionHandler(source, "organizer").ServeHTTP(organizer, httptest.NewRequest(http.MethodGet, "/api/pockets/pocket-one/items/item-one/organizer", nil))
	if organizer.Code != http.StatusOK || !strings.Contains(organizer.Body.String(), `"itemId":"item-one"`) {
		t.Fatalf("organizer: %d %s", organizer.Code, organizer.Body.String())
	}
	decision := httptest.NewRecorder()
	NewPocketItemActionHandler(source, "organizer-decision").ServeHTTP(decision, httptest.NewRequest(http.MethodPost, "/api/pockets/pocket-one/items/item-one/organizer/approve", nil))
	if decision.Code != http.StatusAccepted || !strings.Contains(decision.Body.String(), `"decision":"approve"`) {
		t.Fatalf("decision: %d %s", decision.Code, decision.Body.String())
	}
}
