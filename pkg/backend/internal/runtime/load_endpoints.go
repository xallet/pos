package runtime

import (
	"errors"
	"fmt"
	"net"
	"runtime"
	"sort"
	"strings"
)

func (s *Store) PublishLoadEndpoints(
	load Manifest,
	endpoints map[string]EndpointSpec,
	advertiseHost string,
	enabled bool,
) ([]NodeEndpoint, error) {
	control := s.ControlPlane()
	if control == nil {
		return nil, ErrControlPlaneNotConfigured
	}
	entity, err := control.GetEntity()
	if err != nil {
		return nil, err
	}
	identity, err := s.LocalIdentity()
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(endpoints))
	for name := range endpoints {
		names = append(names, name)
	}
	sort.Strings(names)

	inputs := make([]NodeEndpointInput, 0, len(names))
	capabilities := []string{"load.runtime"}
	for _, name := range names {
		endpoint := endpoints[name]
		if endpoint.Published <= 0 || endpoint.Protocol != "http" ||
			endpoint.Visibility == "private" || endpoint.Visibility == "application" {
			continue
		}
		if endpoint.Visibility == "entity" && isLoopbackAdvertiseHost(advertiseHost) {
			return nil, fmt.Errorf("entity endpoint %s requires a non-loopback XALLET_ADVERTISE_HOST", name)
		}
		capability := strings.TrimSpace(endpoint.Capability)
		if capability == "" {
			continue
		}
		value := enabled
		inputs = append(inputs, NodeEndpointInput{
			ID:         loadEndpointID(load.ID, name),
			Capability: capability,
			URL:        fmt.Sprintf("http://%s:%d", advertiseHost, endpoint.Published),
			Enabled:    &value,
		})
		capabilities = append(capabilities, capability)
	}
	if len(inputs) == 0 {
		return []NodeEndpoint{}, nil
	}

	node, exists := s.GetNode(identity.NodeID)
	if exists && node.EntityID != entity.ID {
		return nil, errors.New("local node belongs to another entity")
	}
	nodeKind, peerRole, parentNodeID := NodeKindHost, PeerRoleMain, ""
	placement := NodePlacementDevice
	platform := runtime.GOOS
	syncCursor := ""
	if exists {
		capabilities = append(capabilities, node.Capabilities...)
		nodeKind, peerRole, parentNodeID = node.NodeKind, node.PeerRole, node.ParentNodeID
		placement = node.Placement
		if node.Platform != "" {
			platform = node.Platform
		}
		syncCursor = node.SyncCursor
	}
	capabilities = uniqueSortedStrings(capabilities)
	if _, err := s.UpsertNode(NodeRecordInput{
		NodeID:         identity.NodeID,
		EntityID:       entity.ID,
		NodeKind:       nodeKind,
		PeerRole:       peerRole,
		ParentNodeID:   parentNodeID,
		Placement:      placement,
		Platform:       platform,
		Capabilities:   capabilities,
		PublicKey:      identity.PublicKey,
		RPCCertificate: identity.RPCCertificate,
		TrustLevel:     NodeTrustTrusted,
		SyncCursor:     syncCursor,
	}); err != nil {
		return nil, err
	}

	published := make([]NodeEndpoint, 0, len(inputs))
	for _, input := range inputs {
		value, err := control.UpsertEndpoint(identity.NodeID, input)
		if err != nil {
			return published, err
		}
		published = append(published, value)
	}
	return published, nil
}

func loadEndpointID(loadID, name string) string {
	replacer := strings.NewReplacer(".", "-", "_", "-", "/", "-")
	return "ep-load-" + replacer.Replace(loadID) + "-" + replacer.Replace(name)
}

func isLoopbackAdvertiseHost(host string) bool {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

func uniqueSortedStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}
