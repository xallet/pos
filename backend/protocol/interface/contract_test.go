package interfaceprotocol

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFacadeCallRoundTripValidation(t *testing.T) {
	call := NewFacadeCall("request-one:facade", "xallet-api-v1", "v1.status", []byte(`{"computerId":"computer-one"}`), time.Time{})
	if err := call.Validate(); err != nil {
		t.Fatal(err)
	}
	response := NewFacadeResponse(call, []byte(`{"ownership":"unowned"}`))
	if err := response.Validate(call); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	var decoded FacadeResponse
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := decoded.Validate(call); err != nil {
		t.Fatal(err)
	}
}

func TestRequestRemovesTransportCredentials(t *testing.T) {
	request, err := http.NewRequest(http.MethodPost, "http://localhost/v1/pockets?cursor=one", strings.NewReader("body"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Add("X-Request-Id", "one")
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Cookie", "session=secret")
	wire := NewRequest("request-one", "xallet-api-v1", request, []byte("body"))
	if err := wire.Validate(); err != nil {
		t.Fatal(err)
	}
	if wire.Headers["Authorization"] != nil || wire.Headers["Cookie"] != nil || wire.Headers["X-Request-Id"][0] != "one" {
		t.Fatalf("sensitive headers crossed Interface boundary: %#v", wire.Headers)
	}
}

func TestResponseValidationBoundsBodyAndStatus(t *testing.T) {
	request := Request{Protocol: Version, RequestID: "request-one", InterfaceID: "xallet-api-v1", Operation: OperationHandleHTTP, Method: http.MethodGet, Path: "/v1/status"}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	response := NewResponse(request, http.StatusOK, nil, []byte("ok"))
	if err := response.Validate(request); err != nil {
		t.Fatal(err)
	}
	response.Status = http.StatusContinue
	response.Error = "failed"
	if err := response.Validate(request); err == nil {
		t.Fatal("expected error on error response with a successful status")
	}
	response = NewResponse(request, http.StatusOK, nil, make([]byte, MaxBodyBytes+1))
	if err := response.Validate(request); err == nil {
		t.Fatal("expected oversized response body rejection")
	}
}
