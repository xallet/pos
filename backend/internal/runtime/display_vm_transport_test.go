package runtime

import (
	"testing"

	"github.com/akive/xallet/backend/internal/display"
)

func TestVMDisplayTransportMapsGraphics(t *testing.T) {
	endpoint, err := VMDisplayTransport(VMSpec{
		Graphics: "vnc", Endpoints: map[string]EndpointSpec{"vnc": {Target: 5900, Published: 15900}},
	}, "vm.example")
	if err != nil || endpoint.Kind != display.TransportVNC || endpoint.URL != "vnc://vm.example:15900" {
		t.Fatalf("VM VNC endpoint = %#v, %v", endpoint, err)
	}
	rdp, err := VMDisplayTransport(VMSpec{
		Graphics: "rdp", Endpoints: map[string]EndpointSpec{"rdp": {Target: 3389, Published: 13389}},
	}, "vm.example")
	if err != nil || rdp.Kind != display.TransportRDP || rdp.URL != "rdp://vm.example:13389" {
		t.Fatalf("VM RDP endpoint = %#v, %v", rdp, err)
	}
	if _, err := VMDisplayTransport(VMSpec{Graphics: "headless"}, "vm.example"); err == nil {
		t.Fatal("headless VM unexpectedly exposed a display transport")
	}
}
