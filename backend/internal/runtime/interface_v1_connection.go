package runtime

import (
	"errors"
	"sort"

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

func (s *Server) v1Connections(control *ControlPlane) ([]V1Connection, error) {
	accounts, err := control.ListAccountLinks()
	if err != nil {
		return nil, err
	}
	entity, err := control.GetEntity()
	if err != nil {
		return nil, err
	}
	values := make([]V1Connection, 0, len(accounts)+len(s.store.ListNodeTopologies()))
	for _, account := range accounts {
		values = append(values, v1ConnectionFromAccount(account))
	}
	for _, node := range s.store.ListNodeTopologies() {
		if node.EntityID == entity.ID {
			values = append(values, v1ConnectionFromNodeTopology(node))
		}
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values, nil
}

func (s *Server) v1Connection(control *ControlPlane, id string) (V1Connection, error) {
	values, err := s.v1Connections(control)
	if err != nil {
		return V1Connection{}, err
	}
	for _, value := range values {
		if value.ID == id {
			return value, nil
		}
	}
	return V1Connection{}, ErrRoutingResourceNotFound
}

func (s *Server) v1Account(control *ControlPlane, id string) (AccountLink, error) {
	values, err := control.ListAccountLinks()
	if err != nil {
		return AccountLink{}, err
	}
	for _, value := range values {
		if value.ID == id {
			return value, nil
		}
	}
	return AccountLink{}, ErrRoutingResourceNotFound
}

func v1ConnectionFromAccount(account AccountLink) V1Connection {
	return V1Connection{ID: "account:" + account.ID, Kind: "account", Name: account.Label, Status: string(account.Status), Provider: account.Provider, UpdatedAt: account.UpdatedAt}
}

func v1ConnectionFromNodeTopology(node NodeTopology) V1Connection {
	kind := "device"
	if node.NodeKind == NodeKindHost || node.NodeKind == NodeKindGuest {
		kind = "computer"
	}
	capabilities := map[string]bool{}
	for _, peer := range node.Peers {
		for _, capability := range peer.Capabilities {
			capabilities[capability] = true
		}
	}
	values := make([]string, 0, len(capabilities))
	for capability := range capabilities {
		values = append(values, capability)
	}
	sort.Strings(values)
	return V1Connection{ID: kind + ":" + node.NodeID, Kind: kind, Name: node.Platform, Status: string(node.TrustLevel), ComputerID: node.NodeID, Capabilities: values, UpdatedAt: node.UpdatedAt}
}
