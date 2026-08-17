package runtime

import (
	"testing"

	"github.com/akive/xallet/backend/internal/display"
)

func TestViewerEndpointSelectsAuthenticatedVirtualizerTransports(t *testing.T) {
	t.Parallel()

	surface := display.Surface{Endpoints: []display.Endpoint{
		{Name: "vnc-websocket", Protocol: "vnc.websocket", URL: "ws://127.0.0.1:16080/v1/vnc", Visibility: "private"},
		{Name: "rdp-websocket", Protocol: "rdp.websocket", URL: "ws://127.0.0.1:16081/v1/rdp", Visibility: "private"},
		{Name: "spice-websocket", Protocol: "spice.websocket", URL: "ws://127.0.0.1:16082/v1/spice", Visibility: "private"},
	}}
	for _, transport := range []display.TransportKind{display.TransportVNC, display.TransportRDP, display.TransportSPICE} {
		endpoint, capabilities, err := viewerEndpoint(display.ViewerSessionSpec{Transport: transport}, surface)
		if err != nil {
			t.Fatalf("%s endpoint: %v", transport, err)
		}
		if endpoint.Kind != transport || !endpoint.Authenticated || len(capabilities) != 1 || capabilities[0] != "display.view" {
			t.Fatalf("%s endpoint = %#v capabilities=%#v", transport, endpoint, capabilities)
		}
	}
}
