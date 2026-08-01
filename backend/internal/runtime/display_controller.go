package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
	"github.com/akive/xallet/backend/internal/display/cdp"
	"github.com/akive/xallet/backend/internal/display/webscene"
)

func (i DisplayEngineInstance) Endpoint(protocol string) (DisplayEngineEndpoint, bool) {
	protocol = strings.TrimSpace(protocol)
	for _, endpoint := range i.Endpoints {
		if endpoint.Protocol == protocol && strings.TrimSpace(endpoint.URL) != "" {
			return endpoint, true
		}
	}
	return DisplayEngineEndpoint{}, false
}

func AttachWebSceneController(
	ctx context.Context,
	instance DisplayEngineInstance,
	rawOptions json.RawMessage,
) (display.Controller, error) {
	endpoint, ok := instance.Endpoint("cdp")
	if !ok {
		return nil, fmt.Errorf(
			"display engine instance %q does not advertise a CDP endpoint",
			instance.InstanceID,
		)
	}
	return webscene.AttachWithOptions(ctx, endpoint.URL, rawOptions)
}

// AttachCDPController connects Xallet's display controller to a CDP endpoint
// advertised by a Jangolova engine instance. An explicit address in options is
// retained for attaching to independently managed browsers.
func AttachCDPController(
	ctx context.Context,
	instance DisplayEngineInstance,
	rawOptions json.RawMessage,
) (display.Controller, error) {
	options, err := cdp.DecodeOptions(rawOptions)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(options.Address) == "" {
		endpoint, ok := instance.Endpoint("cdp")
		if !ok {
			return nil, fmt.Errorf(
				"display engine instance %q does not advertise a CDP endpoint",
				instance.InstanceID,
			)
		}
		options.Address = endpoint.URL
	}
	return cdp.Attach(ctx, options)
}
