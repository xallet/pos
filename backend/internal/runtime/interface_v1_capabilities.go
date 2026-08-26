package runtime

import (
	"errors"
	"sort"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Capabilities exposes only public capability projections to the HTTP
// Interface Package. The runtime retains inventory lookup and kernel
// resolution behind this facade method.
func (f serverInterfaceFacade) V1Capabilities() ([]httpinterface.V1Capability, error) {
	control, ok := f.server.routing()
	if !ok {
		return nil, errors.New("xallet control plane is unavailable")
	}
	values, _, err := f.server.publicV1Capabilities(control)
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values, err
}

// V1CapabilityExplanation resolves a public capability without giving the
// Interface Package access to runtime inventories or kernel candidates.
func (f serverInterfaceFacade) V1CapabilityExplanation(id string) (httpinterface.V1CapabilityExplanation, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1CapabilityExplanation{}, false, errors.New("xallet control plane is unavailable")
	}
	values, reasons, err := f.server.publicV1Capabilities(control)
	if err != nil {
		return httpinterface.V1CapabilityExplanation{}, false, err
	}
	for _, value := range values {
		if value.ID != id {
			continue
		}
		trail, err := f.server.resolveV1Capability(control, value)
		if err != nil {
			return httpinterface.V1CapabilityExplanation{}, false, err
		}
		return httpinterface.V1CapabilityExplanation{
			Capability: value, Reasons: reasons[value.ID], Resolution: v1CapabilityResolutionFromKernel(trail),
		}, true, nil
	}
	return httpinterface.V1CapabilityExplanation{}, false, nil
}
