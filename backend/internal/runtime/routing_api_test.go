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
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(".", HostDesktop, store, nil))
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

	protected := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(".", HostDesktop, store, nil))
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
