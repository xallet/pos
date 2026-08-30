package runtime

import (
	"encoding/json"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// computerMonitorSource maps the kernel's private store and control-plane
// records to public, privacy-safe HTTP documents.
type computerMonitorSource struct{ server *Server }

func (source computerMonitorSource) LocalPeerIdentity() (json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("computer monitor source unavailable")
	}
	identity, err := source.server.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	return json.Marshal(identity)
}

func (source computerMonitorSource) ComputerMonitor() (json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("computer monitor source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	entries, err := control.ListComputerMonitorEntries()
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"computers": entries})
}

var _ httpinterface.ComputerMonitorSource = computerMonitorSource{}
