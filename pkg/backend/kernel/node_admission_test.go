package kernel

import (
	"errors"
	"testing"
)

func TestAdmitNodeOwnsEntityClassAndTrustPolicy(t *testing.T) {
	node := NodeRecord{
		NodeID: "node:one", EntityID: "entity:one", NodeKind: NodeKindHost,
		PeerRole: PeerRoleMain, TrustLevel: NodeTrustPaired,
	}
	request := NodeAdmissionRequest{EntityID: "entity:one", Class: NodeAdmissionMain, Trust: NodeTrustControl}
	if err := AdmitNode(node, request); err != nil {
		t.Fatalf("paired Main Node was rejected: %v", err)
	}
	request.EntityID = "entity:other"
	if err := AdmitNode(node, request); !errors.Is(err, ErrNodeEntityMismatch) {
		t.Fatalf("wrong Entity error=%v", err)
	}
	request.EntityID = node.EntityID
	request.Class = NodeAdmissionLink
	if err := AdmitNode(node, request); !errors.Is(err, ErrNodeClassMismatch) {
		t.Fatalf("wrong class error=%v", err)
	}
	request.Class = NodeAdmissionRuntime
	request.Trust = NodeTrustPairedOnly
	if err := AdmitNode(node, request); err != nil {
		t.Fatalf("paired-only admission rejected paired Node: %v", err)
	}
	request.Trust = NodeTrustFull
	if err := AdmitNode(node, request); !errors.Is(err, ErrNodeTrustInsufficient) {
		t.Fatalf("partial trust error=%v", err)
	}
	node.TrustLevel = NodeTrustTrusted
	if err := AdmitNode(node, request); err != nil {
		t.Fatalf("fully trusted runtime Node was rejected: %v", err)
	}
}

func TestValidNodeTrustLevelRejectsUnknownValues(t *testing.T) {
	for _, value := range []NodeTrustLevel{NodeTrustUntrusted, NodeTrustPaired, NodeTrustTrusted} {
		if !ValidNodeTrustLevel(value) {
			t.Fatalf("valid trust %q rejected", value)
		}
	}
	if ValidNodeTrustLevel("owner") {
		t.Fatal("unknown trust level was accepted")
	}
}
