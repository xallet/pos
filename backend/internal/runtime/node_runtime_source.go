package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type nodeRuntimeInterfaceSource struct{ server *Server }

func (source nodeRuntimeInterfaceSource) ListNodeLoads(_ context.Context, nodeID string) (httpinterface.InterfaceResponse, error) {
	control, node, response := source.nodeControl(nodeID)
	if response != nil {
		return *response, nil
	}
	if !isRuntimePeer(node) {
		return nodeRuntimeSourceError(http.StatusUnprocessableEntity, "node is not a Computer host"), nil
	}
	values, err := control.ListComputerLoadViews(node.NodeID)
	if err != nil {
		return nodeRuntimeSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return nodeRuntimeSourceJSON(http.StatusOK, map[string]any{"nodeId": node.NodeID, "loads": values})
}

func (source nodeRuntimeInterfaceSource) ListNodeRouteLeases(_ context.Context, nodeID string) (httpinterface.InterfaceResponse, error) {
	control, node, response := source.nodeControl(nodeID)
	if response != nil {
		return *response, nil
	}
	values, err := control.ListRouteLeases("")
	if err != nil {
		return nodeRuntimeSourceError(routingErrorStatus(err), err.Error()), nil
	}
	leases := make([]httpinterface.RouteLeaseView, 0, len(values))
	for _, value := range values {
		if value.SourceNodeID == node.NodeID || value.TargetNodeID == node.NodeID {
			leases = append(leases, routeLeaseView(value))
		}
	}
	return nodeRuntimeSourceJSON(http.StatusOK, map[string]any{
		"schema": "xallet.route-leases.v1", "routeLeases": leases,
		"count": len(leases), "observedAt": time.Now().UTC(),
	})
}

func (source nodeRuntimeInterfaceSource) nodeControl(nodeID string) (*ControlPlane, NodeRecord, *httpinterface.InterfaceResponse) {
	if source.server == nil || source.server.store == nil {
		response := nodeRuntimeSourceError(http.StatusServiceUnavailable, "Node runtime source unavailable")
		return nil, NodeRecord{}, &response
	}
	node, found := source.server.store.GetNode(nodeID)
	if !found {
		response := nodeRuntimeSourceError(http.StatusNotFound, "node not found")
		return nil, NodeRecord{}, &response
	}
	control, ok := source.server.routing()
	if !ok {
		response := nodeRuntimeSourceError(http.StatusServiceUnavailable, "routing unavailable")
		return nil, NodeRecord{}, &response
	}
	entity, err := control.GetEntity()
	if err != nil {
		response := nodeRuntimeSourceError(routingErrorStatus(err), err.Error())
		return nil, NodeRecord{}, &response
	}
	if node.EntityID != entity.ID {
		response := nodeRuntimeSourceError(http.StatusNotFound, "node not found")
		return nil, NodeRecord{}, &response
	}
	return control, node, nil
}

func nodeRuntimeSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func nodeRuntimeSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.NodeRuntimeSource = nodeRuntimeInterfaceSource{}
