package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
)

// WebviewFallbackFactory is registered by the daemon entrypoint only for the
// unconfigured development fallback. The runtime itself knows only the
// display target and the Webview contract; composed operation uses the
// selected Webview Organizer Package through webview_package_adapter.go.
type WebviewFallbackFactory func(context.Context, string, string, json.RawMessage) (display.Controller, error)

var webviewFallbackFactory WebviewFallbackFactory

func SetWebviewFallbackFactory(factory WebviewFallbackFactory) {
	webviewFallbackFactory = factory
}

func AttachWebSceneController(
	ctx context.Context,
	target DisplayInteractionTarget,
	rawOptions json.RawMessage,
) (display.Controller, error) {
	endpoint, ok := target.Endpoint("cdp")
	if !ok {
		return nil, fmt.Errorf(
			"display target %q does not advertise a CDP endpoint",
			target.Kind,
		)
	}
	if webviewFallbackFactory == nil {
		return nil, fmt.Errorf("Webview Organizer Package is not selected")
	}
	return webviewFallbackFactory(ctx, "webscene", endpoint.URL, rawOptions)
}

// AttachCDPController connects Xallet's display controller to a CDP endpoint
// owned by the target. Jangolova interaction instances consume the same target
// contract but do not own or return its endpoints.
func AttachCDPController(
	ctx context.Context,
	target DisplayInteractionTarget,
	rawOptions json.RawMessage,
) (display.Controller, error) {
	var options struct {
		Address string `json:"address"`
	}
	if len(rawOptions) > 0 {
		_ = json.Unmarshal(rawOptions, &options)
	}
	endpoint, ok := target.Endpoint("cdp")
	if !ok && strings.TrimSpace(options.Address) == "" {
		return nil, fmt.Errorf(
			"display target %q does not advertise a CDP endpoint",
			target.Kind,
		)
	}
	address := ""
	if ok {
		address = endpoint.URL
	}
	if webviewFallbackFactory == nil {
		return nil, fmt.Errorf("Webview Organizer Package is not selected")
	}
	return webviewFallbackFactory(ctx, "cdp", address, rawOptions)
}
