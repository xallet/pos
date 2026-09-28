package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	transportrpc "github.com/xallet/xallet/transport/rpc"
)

func TestNodeTopologySeparatesNodeKindsAndPeerRoles(t *testing.T) {
	store, _ := newRoutingTestStore(t)

	main, err := store.UpsertNode(NodeRecordInput{
		NodeID:     "host-main",
		EntityID:   "entity-topology",
		NodeKind:   NodeKindHost,
		PeerRole:   PeerRoleMain,
		Placement:  NodePlacementDevice,
		Platform:   "desktop",
		TrustLevel: NodeTrustTrusted,
	})
	if err != nil {
		t.Fatal(err)
	}
	if main.NodeKind != NodeKindHost || main.PeerRole != PeerRoleMain {
		t.Fatalf("unexpected main topology: %#v", main)
	}

	link, err := store.UpsertNode(NodeRecordInput{
		NodeID:       "browser-link",
		EntityID:     "entity-topology",
		ParentNodeID: main.NodeID,
		PeerRole:     PeerRoleLink,
		Placement:    NodePlacementDevice,
		Platform:     "chrome",
		TrustLevel:   NodeTrustPaired,
	})
	if err != nil {
		t.Fatal(err)
	}
	if link.NodeKind != "" || link.PeerRole != PeerRoleLink || link.ParentNodeID != main.NodeID {
		t.Fatalf("unexpected browser Link topology: %#v", link)
	}
}

func TestPairingAttachesLinksAndClassifiesGuestSyncPeer(t *testing.T) {
	store, _ := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}

	linkToken, err := store.CreatePairingToken(PairingTokenInput{
		EntityID:         "entity-topology",
		AllowedPeerRoles: []PeerRole{PeerRoleLink},
	})
	if err != nil {
		t.Fatal(err)
	}
	linkKey := newTestNodeKey(t)
	link, err := store.ClaimPairingToken(signedPairingClaim(t, linkToken.Token, linkKey, NodeRecordInput{
		NodeID:    "browser-link",
		EntityID:  "entity-topology",
		PeerRole:  PeerRoleLink,
		Placement: NodePlacementDevice,
		Platform:  "chrome",
		PublicKey: linkKey.publicKey,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if link.PeerRole != PeerRoleLink || link.ParentNodeID != identity.NodeID {
		t.Fatalf("link was not attached to pairing gateway %q: %#v", identity.NodeID, link)
	}

	guestToken, err := store.CreatePairingToken(PairingTokenInput{
		EntityID:         "entity-topology",
		AllowedPeerRoles: []PeerRole{PeerRoleSync},
		Purpose:          guestEnrollmentPurpose,
		ParentNodeID:     identity.NodeID,
	})
	if err != nil {
		t.Fatal(err)
	}
	guestKey := newTestNodeKey(t)
	_, guestCertificate, err := transportrpc.CreateNodeCertificate("guest-sync", guestKey.privateKey, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	guest, err := store.ClaimPairingToken(signedPairingClaim(t, guestToken.Token, guestKey, NodeRecordInput{
		NodeID:         "guest-sync",
		EntityID:       "entity-topology",
		NodeKind:       NodeKindGuest,
		PeerRole:       PeerRoleSync,
		Placement:      NodePlacementRemote,
		Platform:       "linux",
		PublicKey:      guestKey.publicKey,
		RPCCertificate: guestCertificate,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if guest.NodeKind != NodeKindGuest || guest.PeerRole != PeerRoleSync || guest.ParentNodeID != identity.NodeID {
		t.Fatalf("guest did not retain Sync-peer topology: %#v", guest)
	}
}

func TestPersistentStoreRejectsPreProtectedKeyNodeState(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	state := `{"version":8,"nodes":[{"nodeId":"old-main","entityId":"entity","role":"host"}]}`
	if err := os.WriteFile(statePath, []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = NewPersistentStore(HostDesktop, catalog, statePath)
	if err == nil || !strings.Contains(err.Error(), "predates protected node-key storage") {
		t.Fatalf("expected protected-key storage reset error, got %v", err)
	}
}
