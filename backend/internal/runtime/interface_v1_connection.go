package runtime

import (
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Connections exposes read-only connection projections to the HTTP
// Interface Package. Mutating account and pairing operations remain in the
// runtime until their request contracts are extracted.
func (f serverInterfaceFacade) V1Connections() ([]httpinterface.V1Connection, error) {
	control, ok := f.server.routing()
	if !ok {
		return nil, errors.New("xallet control plane is unavailable")
	}
	return f.server.v1Connections(control)
}

func (f serverInterfaceFacade) V1Connection(id string) (httpinterface.V1Connection, bool, error) {
	values, err := f.V1Connections()
	if err != nil {
		return httpinterface.V1Connection{}, false, err
	}
	for _, value := range values {
		if value.ID == id {
			return value, true, nil
		}
	}
	return httpinterface.V1Connection{}, false, nil
}
