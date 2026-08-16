package pluginprotocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestServeRoundTripsPluginHandshake(t *testing.T) {
	input := `{"protocol":"xallet.plugin.v1","requestId":"handshake-1","operation":"handshake"}`
	var output bytes.Buffer
	err := Serve(strings.NewReader(input), &output, func(request Request) Response {
		return NewHandshakeResponse(request, Descriptor{ID: "cloudflare", Version: "0.1.0", Kinds: []Kind{KindVirtualizer}, Capabilities: []string{string(CapabilityApply)}})
	})
	if err != nil {
		t.Fatalf("serve plugin request: %v", err)
	}
	var response Response
	if err := json.NewDecoder(&output).Decode(&response); err != nil {
		t.Fatalf("decode plugin response: %v", err)
	}
	if !response.OK || response.Protocol != Version || response.Plugin == nil || response.Plugin.ID != "cloudflare" {
		t.Fatalf("unexpected response: %+v", response)
	}
}
