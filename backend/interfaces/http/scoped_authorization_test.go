package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type scopedAuthorizationSourceStub struct{}

func (scopedAuthorizationSourceStub) ListScopedGrants(_ context.Context, request ScopedAuthorizationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"subject":"` + request.SubjectID + `","grants":[]}`)}, nil
}
func (scopedAuthorizationSourceStub) CreateScopedGrant(_ context.Context, request ScopedAuthorizationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"subject":"` + request.SubjectID + `"}`), Status: http.StatusCreated}, nil
}
func (scopedAuthorizationSourceStub) ListScopedApprovals(_ context.Context, request ScopedAuthorizationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"subject":"` + request.SubjectID + `","approvals":[]}`)}, nil
}
func (scopedAuthorizationSourceStub) DecideScopedApproval(_ context.Context, request ScopedAuthorizationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"approvalId":"` + request.ApprovalID + `","decision":"` + request.Decision + `"}`)}, nil
}

func TestScopedAuthorizationHandlerDispatchesGrantsAndApprovals(t *testing.T) {
	handler := NewScopedAuthorizationHandler(scopedAuthorizationSourceStub{}, "pocket")
	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
		status int
	}{
		{http.MethodGet, "/api/pockets/pocket-one/grants", "", `"grants":[]`, http.StatusOK},
		{http.MethodPost, "/api/pockets/pocket-one/grants", `{}`, `"subject":"pocket-one"`, http.StatusCreated},
		{http.MethodGet, "/api/pockets/pocket-one/approvals", "", `"approvals":[]`, http.StatusOK},
		{http.MethodPost, "/api/pockets/pocket-one/approvals/approval-one/approve", `{}`, `"decision":"approve"`, http.StatusOK},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.want) {
			t.Fatalf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
