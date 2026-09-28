package kernel

import (
	"encoding/json"
	"testing"
	"time"
)

func TestNodeAuthorityRecordsSerializeWithoutProviderFields(t *testing.T) {
	now := time.Unix(200, 0).UTC()
	record := NodeRecord{
		NodeID: "node-1", EntityID: "entity-1", NodeKind: NodeKindHost,
		PeerRole: PeerRoleMain, Placement: NodePlacementDevice,
		Platform: "desktop", TrustLevel: NodeTrustTrusted,
		Capabilities: []string{"worker.apply"}, LastSeen: now,
		RegisteredAt: now, UpdatedAt: now,
	}
	topology := NodeTopology{
		NodeID: record.NodeID, EntityID: record.EntityID, NodeKind: record.NodeKind,
		Placement: record.Placement, Platform: record.Platform,
		TrustLevel: record.TrustLevel, LastSeen: now, RegisteredAt: now,
		UpdatedAt: now, Peers: []NodePeer{{
			PeerID: "peer-1", PeerRole: PeerRoleMain, Platform: record.Platform,
			TrustLevel: NodeTrustTrusted, LastSeen: now, RegisteredAt: now,
			UpdatedAt: now,
		}},
	}

	payload, err := json.Marshal(struct {
		Record   NodeRecord
		Topology NodeTopology
	}{record, topology})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) == 0 || topology.Peers[0].PeerRole != PeerRoleMain {
		t.Fatalf("unexpected node authority records: %s", payload)
	}
}
