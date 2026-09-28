package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoutingAPIEntityAccountGrantRouteAndAuthorization(t *testing.T) {
	store, _ := newRoutingTestStore(t)
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(".", HostDesktop, store, nil))
	handler := server.Routes()

	requestJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(body)
		request := httptest.NewRequest(method, path, bytes.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	response := requestJSON(http.MethodPut, "/api/entity", EntityInput{ID: "entity-1", DisplayName: "Ada"})
	if response.Code != http.StatusOK {
		t.Fatalf("entity: %d %s", response.Code, response.Body.String())
	}
	response = requestJSON(http.MethodPost, "/api/account-links", AccountLinkInput{AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct", Label: "Personal", Status: AccountActive})
	if response.Code != http.StatusCreated {
		t.Fatalf("account: %d %s", response.Code, response.Body.String())
	}
	var account AccountLink
	_ = json.Unmarshal(response.Body.Bytes(), &account)
	response = requestJSON(http.MethodPost, "/api/grants", GrantInput{Name: "Read messages", AccountLinkID: account.ID, EventTypes: []string{"message"}, AllowedFields: []string{"text"}, Approval: ApprovalEveryTime})
	if response.Code != http.StatusCreated {
		t.Fatalf("grant: %d %s", response.Code, response.Body.String())
	}
	var grant Grant
	_ = json.Unmarshal(response.Body.Bytes(), &grant)
	response = requestJSON(http.MethodPost, "/api/routes", RouteInput{Name: "Forward", AccountLinkID: account.ID, GrantID: grant.ID, TargetCapability: "message.receive"})
	if response.Code != http.StatusCreated {
		t.Fatalf("route: %d %s", response.Code, response.Body.String())
	}
	response = requestJSON(http.MethodGet, "/api/routes", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("list routes: %d", response.Code)
	}
	response = requestJSON(http.MethodPost, "/api/events", ChannelEventInput{
		ID: "observation-1", AdapterID: "telegram-local", Provider: "telegram",
		ProviderAccountID: "acct", ProviderEventID: "local-1", EventType: "message",
		Identity: map[string]any{"chat": "chat-1", "message": "message-1"},
		Text:     "hello", Payload: map[string]any{"message": map[string]any{"text": "hello"}},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("event: %d %s", response.Code, response.Body.String())
	}
	var routedEvent ChannelEvent
	_ = json.Unmarshal(response.Body.Bytes(), &routedEvent)
	if routedEvent.ContentID == "" || routedEvent.PayloadCID == "" {
		t.Fatalf("expected content and payload CIDs, got %#v", routedEvent)
	}
	response = requestJSON(http.MethodGet, "/api/canonical-events/"+routedEvent.ContentID, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("canonical event: %d %s", response.Code, response.Body.String())
	}
	var canonicalResult struct {
		Event        CanonicalEvent     `json:"event"`
		Observations []EventObservation `json:"observations"`
	}
	_ = json.Unmarshal(response.Body.Bytes(), &canonicalResult)
	if canonicalResult.Event.ContentID != routedEvent.ContentID || len(canonicalResult.Observations) != 1 {
		t.Fatalf("unexpected canonical result: %#v", canonicalResult)
	}

	protected := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(".", HostDesktop, store, nil))
	if err := protected.RequireAdminToken("secret"); err != nil {
		t.Fatal(err)
	}
	protectedHandler := protected.Routes()
	request := httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	unauthorized := httptest.NewRecorder()
	protectedHandler.ServeHTTP(unauthorized, request)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthorized.Code)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	request.Header.Set("Authorization", "Bearer secret")
	authorized := httptest.NewRecorder()
	protectedHandler.ServeHTTP(authorized, request)
	if authorized.Code != http.StatusOK {
		t.Fatalf("authorized: %d %s", authorized.Code, authorized.Body.String())
	}
}
