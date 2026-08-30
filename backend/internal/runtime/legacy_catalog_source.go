package runtime

import (
	"encoding/json"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// legacyCatalogSource projects the loaded registry catalog for the legacy
// HTTP Interface Package without exposing the catalog implementation itself.
type legacyCatalogSource struct{ server *Server }

func (source legacyCatalogSource) LegacyHosts() (json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("catalog source unavailable")
	}
	return json.Marshal(map[string]any{
		"active": source.server.host,
		"hosts":  source.server.catalog.Hosts(source.server.host),
	})
}

func (source legacyCatalogSource) LegacyCatalog(host string) (json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("catalog source unavailable")
	}
	if host == "" {
		return json.Marshal(source.server.catalog.List())
	}
	return json.Marshal(source.server.catalog.ForHost(HostKind(host)))
}

var _ httpinterface.LegacyCatalogSource = legacyCatalogSource{}
