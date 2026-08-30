package runtime

import (
	"encoding/json"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// registryServicesSource projects the resolved service catalog to the HTTP
// Interface Package without exposing registry loaders or trust policy.
type registryServicesSource struct{ server *Server }

func (source registryServicesSource) RegistryServices() (json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("registry services source unavailable")
	}
	return json.Marshal(RegistryBundle{
		Schema:   "xallet.registry.bundle.v1",
		Source:   source.server.catalog.RegistrySource(),
		Services: source.server.catalog.RegistryEntries(),
	})
}

var _ httpinterface.RegistryServicesSource = registryServicesSource{}
