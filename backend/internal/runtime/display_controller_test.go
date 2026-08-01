package runtime

import (
	"context"
	"strings"
	"testing"
)

func TestDisplayEngineInstanceEndpoint(t *testing.T) {
	t.Parallel()

	instance := DisplayEngineInstance{
		InstanceID: "browser-1",
		Endpoints: []DisplayEngineEndpoint{
			{Name: "debug", Protocol: "cdp", URL: "http://127.0.0.1:9222"},
		},
	}
	endpoint, ok := instance.Endpoint("cdp")
	if !ok || endpoint.URL != "http://127.0.0.1:9222" {
		t.Fatalf("Endpoint(cdp) = %#v, %t", endpoint, ok)
	}
	if _, ok := instance.Endpoint("vnc"); ok {
		t.Fatal("Endpoint(vnc) unexpectedly succeeded")
	}
}

func TestAttachCDPControllerRequiresAdvertisedEndpoint(t *testing.T) {
	t.Parallel()

	_, err := AttachCDPController(
		context.Background(),
		DisplayEngineInstance{InstanceID: "browser-1"},
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "does not advertise a CDP endpoint") {
		t.Fatalf("AttachCDPController() error = %v", err)
	}
}
