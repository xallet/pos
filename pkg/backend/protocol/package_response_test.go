package protocol

import "testing"

func TestValidateResponseRequiresMatchingEnvelope(t *testing.T) {
	request := Request{Protocol: PackageProtocolVersion, RequestID: "response-1", PackageID: "package:test", Operation: "observe"}
	if err := ValidateRequest(request); err != nil {
		t.Fatal(err)
	}
	valid := NewResponse(request, []byte(`{"status":"ready"}`))
	if err := ValidateResponse(request, valid); err != nil {
		t.Fatal(err)
	}
	for _, response := range []Response{
		{Protocol: "xallet.package.v0", RequestID: request.RequestID, OK: true},
		{Protocol: PackageProtocolVersion, RequestID: "other", OK: true},
		{Protocol: PackageProtocolVersion, RequestID: request.RequestID, OK: true, Error: &Error{Code: "bad", Message: "bad"}},
		{Protocol: PackageProtocolVersion, RequestID: request.RequestID},
	} {
		if err := ValidateResponse(request, response); err == nil {
			t.Fatalf("expected invalid response: %+v", response)
		}
	}
}
