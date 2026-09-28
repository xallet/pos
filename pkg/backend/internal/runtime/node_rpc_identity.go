package runtime

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/xallet/xallet/transport/rpc"
)

// ensureLocalNodeRPCCertificate keeps a public, certificate-pinned mTLS
// identity beside the protected local Node key. It never persists the private
// key: that remains exclusively with the configured NodeKeyStore.
func ensureLocalNodeRPCCertificate(identity *LocalNodeIdentity, now time.Time) error {
	if identity == nil || identity.NodeID == "" {
		return errors.New("local Node identity is required for RPC certificate")
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return errors.New("local Node signing key is invalid for RPC certificate")
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(identity.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("local Node public key is invalid for RPC certificate")
	}
	key := ed25519.PrivateKey(privateKey)
	if !bytes.Equal(key.Public().(ed25519.PublicKey), publicKey) {
		return errors.New("local Node signing key does not match its public key")
	}
	if identity.RPCCertificate == "" {
		_, certificate, createErr := rpc.CreateNodeCertificate(identity.NodeID, key, now)
		if createErr != nil {
			return createErr
		}
		identity.RPCCertificate = certificate
		return nil
	}
	return rpc.ValidateNodeCertificate(identity.RPCCertificate, identity.NodeID, ed25519.PublicKey(publicKey), now)
}

// validateRuntimeNodeRPCCertificate requires the certificate that allows a
// Host or Guest xalletd peer to serve authenticated Node RPC. Link peers are
// intentionally outside this transport and do not carry a certificate.
func validateRuntimeNodeRPCCertificate(input NodeRecordInput) error {
	nodeKind, _, _ := normalizeNodeTopology(input.NodeKind, input.PeerRole, input.ParentNodeID)
	if nodeKind != NodeKindHost && nodeKind != NodeKindGuest {
		return nil
	}
	if input.RPCCertificate == "" {
		return errors.New("runtime Node pairing requires an RPC certificate")
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(input.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("runtime Node pairing requires a valid Ed25519 public key")
	}
	if err := rpc.ValidateNodeCertificate(input.RPCCertificate, input.NodeID, ed25519.PublicKey(publicKey), time.Now().UTC()); err != nil {
		return fmt.Errorf("runtime Node RPC certificate is invalid: %w", err)
	}
	return nil
}

// nodeRecordInput retains the public identity and topology fields when a Node
// received through pairing or replication becomes a local trusted record.
func nodeRecordInput(node NodeRecord) NodeRecordInput {
	return NodeRecordInput{
		NodeID:         node.NodeID,
		EntityID:       node.EntityID,
		NodeKind:       node.NodeKind,
		PeerRole:       node.PeerRole,
		ParentNodeID:   node.ParentNodeID,
		Placement:      node.Placement,
		Platform:       node.Platform,
		Capabilities:   append([]string(nil), node.Capabilities...),
		PublicKey:      node.PublicKey,
		RPCCertificate: node.RPCCertificate,
		TrustLevel:     node.TrustLevel,
		LastSeen:       node.LastSeen,
		SyncCursor:     node.SyncCursor,
	}
}

func validateRuntimeNodeRecordRPCCertificate(node NodeRecord) error {
	return validateRuntimeNodeRPCCertificate(nodeRecordInput(node))
}
