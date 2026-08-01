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
	return webscene.AttachWithOptions(ctx, endpoint.URL, rawOptions)
}

// AttachCDPController connects Xallet's display controller to a CDP endpoint
// owned by the target. Jangolova interaction instances consume the same target
// contract but do not own or return its endpoints.
func AttachCDPController(
	ctx context.Context,
	target DisplayInteractionTarget,
	rawOptions json.RawMessage,
) (display.Controller, error) {
	options, err := cdp.DecodeOptions(rawOptions)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(options.Address) == "" {
		endpoint, ok := target.Endpoint("cdp")
		if !ok {
			return nil, fmt.Errorf(
				"display target %q does not advertise a CDP endpoint",
				target.Kind,
			)
		}
		options.Address = endpoint.URL
	}
	return cdp.Attach(ctx, options)
}
