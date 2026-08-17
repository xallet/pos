package runtime

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
)

// VMDisplayTransport maps the graphics mode and declared host-forwarded
// endpoint of a running VM into the common display transport contract. The VM
// manager remains responsible for boot and teardown; this adapter owns only
// the display-facing identity and endpoint normalization.
func VMDisplayTransport(spec VMSpec, host string) (display.TransportEndpoint, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	switch strings.ToLower(strings.TrimSpace(spec.Graphics)) {
	case "vnc":
		port, ok := vmDisplayPort(spec.Endpoints, "vnc")
		if !ok {
			return display.TransportEndpoint{}, fmt.Errorf("VM VNC graphics requires a vnc endpoint")
		}
		return display.TransportEndpoint{
			Name: "vnc", Kind: display.TransportVNC, Protocol: "vnc",
			URL: "vnc://" + net.JoinHostPort(host, strconv.Itoa(port)), Visibility: "private",
			Authenticated: false,
		}, nil
	case "rdp":
		port, ok := vmDisplayPort(spec.Endpoints, "rdp")
		if !ok {
			return display.TransportEndpoint{}, fmt.Errorf("VM RDP graphics requires an rdp endpoint")
		}
		return display.TransportEndpoint{
			Name: "rdp", Kind: display.TransportRDP, Protocol: "rdp",
			URL: "rdp://" + net.JoinHostPort(host, strconv.Itoa(port)), Visibility: "private",
			Authenticated: false,
		}, nil
	case "virtio", "spice":
		port, ok := vmDisplayPort(spec.Endpoints, "spice")
		if !ok {
			return display.TransportEndpoint{}, fmt.Errorf("VM virtio graphics requires a spice endpoint")
		}
		return display.TransportEndpoint{
			Name: "spice", Kind: display.TransportSPICE, Protocol: "spice",
			URL: "spice://" + net.JoinHostPort(host, strconv.Itoa(port)), Visibility: "private",
			Authenticated: false,
		}, nil
	case "", "headless", "none":
		return display.TransportEndpoint{}, fmt.Errorf("VM graphics mode %q has no display transport", spec.Graphics)
	default:
		return display.TransportEndpoint{}, fmt.Errorf("unsupported VM graphics mode %q", spec.Graphics)
	}
}

func vmDisplayPort(endpoints map[string]EndpointSpec, name string) (int, bool) {
	endpoint, ok := endpoints[name]
	if !ok {
		return 0, false
	}
	port := endpoint.Published
	if port == 0 {
		port = endpoint.Target
	}
	return port, port > 0 && port <= 65535
}
