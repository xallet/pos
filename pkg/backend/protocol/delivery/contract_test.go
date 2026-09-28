package delivery

import (
	"encoding/json"
	"testing"
)

func validRequest() Request {
	return NewSendRequest("request-1", "https://target.example/v1/deliver", "delivery-1", "entity-1", "node-1", "signature", "idem-1", json.RawMessage(`{"event":"safe"}`))
}

func TestRequestValidationKeepsTheDeliveryBoundaryBounded(t *testing.T) {
	if err := validRequest().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Request){
		func(value *Request) { value.Endpoint = "https://user:secret@target.example/deliver" },
		func(value *Request) { value.Endpoint = "https://target.example/deliver?token=secret" },
		func(value *Request) { value.Envelope = json.RawMessage(`[]`) },
		func(value *Request) { value.Signature = "" },
	} {
		value := validRequest()
		mutate(&value)
		if err := value.Validate(); err == nil {
			t.Fatalf("expected invalid request: %+v", value)
		}
	}
}

func TestResponseValidationRejectsUnsafeSuccessShapes(t *testing.T) {
	request := validRequest()
	if err := NewResponse(request, true, 204, false, "accepted").Validate(request); err != nil {
		t.Fatal(err)
	}
	if err := NewResponse(request, true, 503, true, "retry").Validate(request); err == nil {
		t.Fatal("expected invalid success response")
	}
}
