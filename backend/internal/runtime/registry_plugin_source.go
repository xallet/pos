package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// registryPluginSource keeps registry Package lifecycle state behind the
// narrow HTTP Interface Package facade. Supervision and trust remain kernel
// responsibilities; this source only produces the safe public JSON shape.
type registryPluginSource struct{ server *Server }

func (source registryPluginSource) RegistryPlugins(_ context.Context) (json.RawMessage, error) {
	if source.server == nil || source.server.supervisor == nil {
		return nil, errors.New("registry plugin source unavailable")
	}
	return json.Marshal(map[string]any{
		"schema":    "xallet.plugin.registry.v1",
		"source":    source.server.catalog.RegistrySource(),
		"plugins":   source.server.catalog.PluginEntries(),
		"lifecycle": source.server.supervisor.PluginLifecycleStates(),
	})
}

func (source registryPluginSource) RegistryPluginStatus(ctx context.Context, pluginID string) (json.RawMessage, bool, error) {
	if source.server == nil || source.server.supervisor == nil {
		return nil, false, errors.New("registry plugin source unavailable")
	}
	state, err := source.server.supervisor.CheckPluginHealth(ctx, pluginID)
	if err != nil {
		// Keep the Interface Package responsible for the public 404 mapping while
		// avoiding provider error text in the response body.
		return nil, false, nil
	}
	payload, err := json.Marshal(state)
	return payload, true, err
}

func (source registryPluginSource) RegistryPluginAction(ctx context.Context, pluginID, action string) (json.RawMessage, int, error) {
	if source.server == nil || source.server.supervisor == nil {
		return nil, 0, errors.New("registry plugin source unavailable")
	}
	var err error
	switch action {
	case "start":
		err = source.server.supervisor.StartPlugin(ctx, pluginID)
	case "stop":
		err = source.server.supervisor.StopPlugin(ctx, pluginID)
	case "restart":
		err = source.server.supervisor.RestartPlugin(ctx, pluginID)
	case "health":
		_, err = source.server.supervisor.CheckPluginHealth(ctx, pluginID)
	default:
		return nil, http.StatusNotFound, nil
	}
	state := lifecycleStateForPlugin(source.server.supervisor.PluginLifecycleStates(), pluginID)
	if err != nil {
		payload, marshalErr := json.Marshal(map[string]any{
			"error":     "plugin lifecycle operation failed",
			"lifecycle": state,
		})
		if marshalErr != nil {
			return nil, 0, marshalErr
		}
		return payload, http.StatusServiceUnavailable, nil
	}
	if strings.TrimSpace(state.PluginID) == "" {
		state, err = source.server.supervisor.CheckPluginHealth(ctx, pluginID)
		if err != nil {
			return nil, 0, err
		}
	}
	payload, err := json.Marshal(state)
	return payload, http.StatusOK, err
}

var _ httpinterface.RegistryPluginSource = registryPluginSource{}
