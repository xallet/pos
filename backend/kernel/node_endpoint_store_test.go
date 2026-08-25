package kernel

import "time"

var _ NodeEndpointStore = nodeEndpointStoreProbe{}

type nodeEndpointStoreProbe struct{}

func (nodeEndpointStoreProbe) ListNodeEndpoints(string) ([]NodeEndpoint, error) { return nil, nil }
func (nodeEndpointStoreProbe) GetNodeEndpoint(string) (NodeEndpoint, error) {
	return NodeEndpoint{}, nil
}
func (nodeEndpointStoreProbe) PutNodeEndpoint(NodeEndpoint) error { return nil }
func (nodeEndpointStoreProbe) UpdateNodeEndpointStatus(string, int, string, time.Time, time.Time) error {
	return nil
}
