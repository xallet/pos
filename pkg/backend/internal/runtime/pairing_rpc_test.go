package runtime

import (
	"strings"
	"testing"
)

func TestRuntimePairingGatewayBackfillsItsPublicRPCCertificate(t *testing.T) {
	store, _ := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if identity.RPCCertificate == "" {
		t.Fatal("local identity did not expose its public RPC certificate")
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-pairing-upgrade", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted,
	}); err != nil {
		t.Fatal(err)
	}
	source := pairingInterfaceSource{server: NewServer(
		HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}),
	)}
	gateway, err := source.gatewayNodeForRuntimePairing(PairingToken{
		EntityID: "entity-pairing-upgrade", GatewayNodeID: identity.NodeID,
	})
	if err != nil {
		t.Fatalf("backfill pairing gateway certificate: %v", err)
	}
	if gateway.RPCCertificate != identity.RPCCertificate {
		t.Fatalf("gateway returned a different RPC certificate: %+v", gateway)
	}
	if err := validateRuntimeNodeRecordRPCCertificate(*gateway); err != nil {
		t.Fatalf("gateway certificate is not valid for Node RPC: %v", err)
	}
	persisted, found := store.GetNode(identity.NodeID)
	if !found || persisted.RPCCertificate != identity.RPCCertificate {
		t.Fatalf("gateway certificate was not persisted on the local Node record: %+v found=%t", persisted, found)
	}
}

func TestRuntimePairingGatewayRejectsMismatchedLocalPublicKey(t *testing.T) {
	store, _ := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: "entity-pairing-mismatch", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey + "mismatch", TrustLevel: NodeTrustTrusted,
	}); err != nil {
		t.Fatal(err)
	}
	source := pairingInterfaceSource{server: NewServer(
		HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}),
	)}
	_, err = source.gatewayNodeForRuntimePairing(PairingToken{
		EntityID: "entity-pairing-mismatch", GatewayNodeID: identity.NodeID,
	})
	if err == nil || !strings.Contains(err.Error(), "does not match the local Node identity") {
		t.Fatalf("expected local identity mismatch rejection, got %v", err)
	}
}
