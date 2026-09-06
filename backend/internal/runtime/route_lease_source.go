package runtime

import (
	"database/sql"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// routeLeaseSource exposes replicated, provider-neutral route reservations to
// the Runtime Interface Package. Route derivation and gateway admission stay
// in the kernel.
type routeLeaseSource struct{ server *Server }

func (source routeLeaseSource) RouteLeases(pocketID string) ([]httpinterface.RouteLeaseView, error) {
	if source.server == nil {
		return nil, errors.New("route lease source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	values, err := control.ListRouteLeases(pocketID)
	if err != nil {
		return nil, err
	}
	result := make([]httpinterface.RouteLeaseView, 0, len(values))
	for _, value := range values {
		result = append(result, routeLeaseView(value))
	}
	return result, nil
}

func (source routeLeaseSource) RouteLease(id string) (httpinterface.RouteLeaseView, bool, error) {
	if source.server == nil {
		return httpinterface.RouteLeaseView{}, false, errors.New("route lease source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.RouteLeaseView{}, false, errors.New("routing unavailable")
	}
	value, err := control.GetRouteLease(id)
	if errors.Is(err, sql.ErrNoRows) {
		return httpinterface.RouteLeaseView{}, false, nil
	}
	if err != nil {
		return httpinterface.RouteLeaseView{}, false, err
	}
	return routeLeaseView(value), true, nil
}

func (source routeLeaseSource) PocketExists(id string) bool {
	if source.server == nil || source.server.store == nil {
		return false
	}
	_, ok := source.server.store.GetPocketView(id)
	return ok
}

func routeLeaseView(value RouteLease) httpinterface.RouteLeaseView {
	return httpinterface.RouteLeaseView{
		ID: value.ID, EntityID: value.EntityID, PocketID: value.PocketID,
		RouteKey: value.RouteKey, SourceNodeID: value.SourceNodeID,
		TargetNodeID: value.TargetNodeID, Network: value.Network,
		FromService: value.FromService, ToService: value.ToService,
		Endpoint: value.Endpoint, Hostname: value.Hostname, Protocol: value.Protocol,
		Visibility: value.Visibility, GatewayPort: value.GatewayPort,
		BackendPorts: append([]int(nil), value.BackendPorts...), Revision: value.Revision,
		Status: string(value.Status), ExpiresAt: value.ExpiresAt, CreatedAt: value.CreatedAt,
		UpdatedAt: value.UpdatedAt,
	}
}
