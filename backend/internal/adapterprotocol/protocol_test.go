package adapterprotocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestServeRoundTripsOneRequest(t *testing.T) {
	input := `{"protocol":"xallet.adapter.v1","requestId":"load-1:deploy","operation":"deploy","provider":"cloudflare"}`
	var output bytes.Buffer
	err := Serve(strings.NewReader(input), &output, func(request Request) Response {
		return NewResponse(request, Result{Status: "accepted"})
	})
	if err != nil {
		t.Fatalf("serve adapter request: %v", err)
	}
	var response Response
	if err := json.NewDecoder(&output).Decode(&response); err != nil {
		t.Fatalf("decode adapter response: %v", err)
	}
	if !response.OK || response.Protocol != Version || response.RequestID != "load-1:deploy" {
		t.Fatalf("unexpected response: %+v", response)
	}
}
