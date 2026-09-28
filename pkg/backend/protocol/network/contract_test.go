package network

import "testing"

func TestTCPRequestValidation(t *testing.T) {
	request := NewTCPRequest("tcp-1", "127.0.0.1:8443")
	if err := request.Validate(); err != nil {
		t.Fatalf("valid TCP request was rejected: %v", err)
	}
}

func TestTCPRequestRejectsAmbiguousOrUnsafeTargets(t *testing.T) {
	for _, request := range []Request{
		NewTCPRequest("missing", ""),
		NewTCPRequest("port", "127.0.0.1:0"),
		NewTCPRequest("path", "127.0.0.1:8443/path"),
		{Protocol: Version, RequestID: "both", Operation: OperationProbeTCP, URL: "https://example.test", Address: "127.0.0.1:8443"},
	} {
		if err := request.Validate(); err == nil {
			t.Fatalf("invalid TCP request was accepted: %+v", request)
		}
	}
}
