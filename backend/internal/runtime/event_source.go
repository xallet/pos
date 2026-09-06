package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// eventInterfaceSource adapts kernel event persistence and routing to the
// narrow Interface Package contract. HTTP path parsing and response ownership
// stay in backend/interfaces/http.
type eventInterfaceSource struct{ server *Server }

func (source eventInterfaceSource) ListEvents(_ context.Context, limit int) (json.RawMessage, error) {
	if source.server == nil || source.server.store == nil {
		return nil, errors.New("event source unavailable")
	}
	return json.Marshal(map[string]any{"events": source.server.store.ListEvents(limit)})
}

func (source eventInterfaceSource) IngestEvent(_ context.Context, adapterID string, body json.RawMessage) (httpinterface.EventResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.EventResponse{}, errors.New("event source unavailable")
	}
	var input ChannelEventInput
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&input); err != nil {
		return eventSourceError(http.StatusBadRequest, "invalid event payload"), nil
	}
	if adapterID != "" {
		input.AdapterID = adapterID
	}
	if strings.TrimSpace(input.AdapterID) == "" {
		return eventSourceError(http.StatusBadRequest, "adapterId is required"), nil
	}
	if strings.TrimSpace(input.Provider) == "" {
		return eventSourceError(http.StatusBadRequest, "provider is required"), nil
	}
	event := source.server.store.IngestEvent(input)
	if controlPlane := source.server.store.ControlPlane(); controlPlane != nil {
		if err := controlPlane.RouteEvent(event); err != nil {
			source.server.store.AppendLog(input.AdapterID, "route event %s: %v", event.ID, err)
		} else if resolved, ok := source.server.store.GetEvent(event.ID); ok {
			event = resolved
		}
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return httpinterface.EventResponse{}, err
	}
	return httpinterface.EventResponse{Payload: payload, Status: http.StatusCreated}, nil
}

func (source eventInterfaceSource) CanonicalEvents(_ context.Context, contentID string, limit int) (httpinterface.EventResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.EventResponse{}, errors.New("event source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.EventResponse{}, errors.New("routing unavailable")
	}
	if contentID == "" {
		values, err := control.ListCanonicalEvents(limit)
		if err != nil {
			return eventSourceRoutingError(err), nil
		}
		payload, err := json.Marshal(map[string]any{"events": values})
		return httpinterface.EventResponse{Payload: payload, Status: http.StatusOK}, err
	}
	value, observations, err := control.GetCanonicalEvent(contentID)
	if err != nil {
		return eventSourceRoutingError(err), nil
	}
	payload, err := json.Marshal(map[string]any{"event": value, "observations": observations})
	return httpinterface.EventResponse{Payload: payload, Status: http.StatusOK}, err
}

func eventSourceRoutingError(err error) httpinterface.EventResponse {
	payload, _ := json.Marshal(map[string]string{"error": err.Error()})
	return httpinterface.EventResponse{Payload: payload, Status: routingErrorStatus(err)}
}

func eventSourceError(status int, message string) httpinterface.EventResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.EventResponse{Payload: payload, Status: status}
}

var _ httpinterface.EventSource = eventInterfaceSource{}
