package runtime

import (
	"context"
	"strings"
	"testing"
)

func TestDisplayInteractionTargetEndpoint(t *testing.T) {
	t.Parallel()

	target := DisplayInteractionTarget{
		Kind: "browser",
		Endpoints: []DisplayInteractionTargetEndpoint{
			{Name: "debug", Protocol: "cdp", URL: "http://127.0.0.1:9222"},
		},
	}
	endpoint, ok := target.Endpoint("cdp")
	if !ok || endpoint.URL != "http://127.0.0.1:9222" {
		t.Fatalf("Endpoint(cdp) = %#v, %t", endpoint, ok)
	}
	if _, ok := target.Endpoint("vnc"); ok {
		t.Fatal("Endpoint(vnc) unexpectedly succeeded")
	}
}

func TestAttachCDPControllerRequiresAdvertisedEndpoint(t *testing.T) {
	t.Parallel()

	_, err := AttachCDPController(
		context.Background(),
		DisplayInteractionTarget{Kind: "browser"},
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "does not advertise a CDP endpoint") {
		t.Fatalf("AttachCDPController() error = %v", err)
	}
}
