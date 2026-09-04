package runtime

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/tyler-smith/go-bip39/wordlists"
	"golang.org/x/crypto/argon2"
)

const (
	entitySeedSchema        = "xallet.seed.v1"
	entitySeedWordEncoding  = "xallet-english-words-v1"
	entitySeedDerivation    = "xallet-hd-ed25519-hardened"
	entitySeedWordCount     = 24
	entitySeedEntropyBytes  = 30
	entitySeedPhraseBytes   = 33
	entitySeedHeader        = byte(0x10) // v1 in the high nibble
	entitySeedPassphrase    = byte(0x01)
	entitySeedPurpose       = uint32(0x58414C4C) // XALL
	entitySeedEntityIndex   = uint32(0)
	entitySeedBranchEntity  = uint32(0)
	entitySeedBranchOwner   = uint32(1)
	entityPeerBindingSchema = "xallet.entity-peer-authority.v1"
)

type entitySeedMaterial struct {
	generated       bool
	phrase          string
	entityID        string
	profileID       string
	identityID      string
	entityPublicKey string
	ownerPublicKey  string
	fingerprint     string
	entityKey       []byte
	coordinator     *packagekernel.EntityPeerAuthorityBinding
}

var xalletSeedWordIndexes = func() map[string]uint16 {
	indexes := make(map[string]uint16, len(wordlists.English))
	for index, word := range wordlists.English {
		indexes[word] = uint16(index)
	}
	return indexes
}()

// prepareEntitySeed uses Xallet's own 24-word seed codec. The English words
// are a vocabulary only: Xallet does not use BIP-39 packing, checksum, or seed
// derivation. The phrase encodes a versioned header, 240-bit root entropy, and
// an Xallet-specific checksum.
func prepareEntitySeed(input EntitySecurityInput) (entitySeedMaterial, error) {
	phrase := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(input.RecoveryPhrase))), " ")
	generated := phrase == ""
	var entropy []byte
	var err error
	if generated {
		entropy = make([]byte, entitySeedEntropyBytes)
		if _, err = rand.Read(entropy); err != nil {
			return entitySeedMaterial{}, fmt.Errorf("generate Entity recovery entropy: %w", err)
		}
		phrase, err = encodeEntitySeedPhrase(entropy, input.RecoveryPassphrase != "")
		if err != nil {
			return entitySeedMaterial{}, err
		}
	} else {
		entropy, err = decodeEntitySeedPhrase(phrase, input.RecoveryPassphrase != "")
		if err != nil {
			return entitySeedMaterial{}, err
		}
	}
	defer clearSecurityBytes(entropy)
	root := deriveEntitySeedRoot(entropy, input.RecoveryPassphrase)
	defer clearSecurityBytes(root)
	entityKey, err := deriveEntitySeedKey(root, entitySeedBranchEntity)
	if err != nil {
		return entitySeedMaterial{}, err
	}
	defer clearSecurityBytes(entityKey)
	ownerKey, err := deriveEntitySeedKey(root, entitySeedBranchOwner)
	if err != nil {
		return entitySeedMaterial{}, err
	}
	defer clearSecurityBytes(ownerKey)
	entityPublicKey := ed25519PublicKey(entityKey)
	ownerPublicKey := ed25519PublicKey(ownerKey)
	fingerprintBytes := sha256.Sum256([]byte(entityPublicKey))
	fingerprint := strings.ToUpper(hex.EncodeToString(fingerprintBytes[:8]))
	entityID := "entity-" + strings.ToLower(hex.EncodeToString(fingerprintBytes[:16]))
	profileHash := sha256.Sum256(append([]byte("xallet.profile.v1:"), fingerprintBytes[:]...))
	identityHash := sha256.Sum256(append([]byte("xallet.identity.v1:"), []byte(ownerPublicKey)...))
	return entitySeedMaterial{
		generated: generated, phrase: phrase, entityID: entityID,
		profileID:       "profile-" + strings.ToLower(hex.EncodeToString(profileHash[:16])),
		identityID:      "identity-" + strings.ToLower(hex.EncodeToString(identityHash[:16])),
		entityPublicKey: entityPublicKey, ownerPublicKey: ownerPublicKey, fingerprint: fingerprint,
		entityKey: append([]byte(nil), entityKey...),
	}, nil
}

func (material *entitySeedMaterial) clear() {
	if material == nil {
		return
	}
	clearSecurityBytes(material.entityKey)
	material.entityKey = nil
}

type entityPeerBindingPayload struct {
	Schema    string                 `json:"schema"`
	EntityID  string                 `json:"entityId"`
	PeerID    string                 `json:"peerId"`
	PeerRole  packagekernel.PeerRole `json:"peerRole"`
	PublicKey string                 `json:"publicKey"`
	IssuedAt  string                 `json:"issuedAt"`
}

func signEntityPeerAuthority(material entitySeedMaterial, peer LocalNodeIdentityView, role PeerRole, issuedAt time.Time) (packagekernel.EntityPeerAuthorityBinding, error) {
	if len(material.entityKey) != ed25519.SeedSize || strings.TrimSpace(peer.NodeID) == "" || strings.TrimSpace(peer.PublicKey) == "" {
		return packagekernel.EntityPeerAuthorityBinding{}, errors.New("Entity and peer signing material are required")
	}
	binding := packagekernel.EntityPeerAuthorityBinding{
		Schema: entityPeerBindingSchema, EntityID: material.entityID, PeerID: peer.NodeID,
		PeerRole: role, PublicKey: peer.PublicKey, IssuedAt: issuedAt.UTC(),
	}
	payload, err := entityPeerAuthorityPayload(binding)
	if err != nil {
		return packagekernel.EntityPeerAuthorityBinding{}, err
	}
	privateKey := ed25519.NewKeyFromSeed(material.entityKey)
	binding.Signature = base64.RawURLEncoding.EncodeToString(ed25519.Sign(privateKey, payload))
	clearSecurityBytes(privateKey)
	return binding, nil
}

func verifyEntityPeerAuthority(binding packagekernel.EntityPeerAuthorityBinding, entityPublicKey string) error {
	if binding.Schema != entityPeerBindingSchema || strings.TrimSpace(binding.EntityID) == "" ||
		strings.TrimSpace(binding.PeerID) == "" || binding.PeerRole != PeerRoleMain ||
		strings.TrimSpace(binding.PublicKey) == "" || binding.IssuedAt.IsZero() || strings.TrimSpace(binding.Signature) == "" {
		return errors.New("Entity peer authority binding is incomplete")
	}
	publicKey, err := base64.RawURLEncoding.DecodeString(entityPublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("Entity authority public key is invalid")
	}
	signature, err := base64.RawURLEncoding.DecodeString(binding.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return errors.New("Entity peer authority signature is invalid")
	}
	payload, err := entityPeerAuthorityPayload(binding)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), payload, signature) {
		return errors.New("Entity peer authority signature does not verify")
	}
	return nil
}

func entityPeerAuthorityPayload(binding packagekernel.EntityPeerAuthorityBinding) ([]byte, error) {
	return json.Marshal(entityPeerBindingPayload{
		Schema: binding.Schema, EntityID: binding.EntityID, PeerID: binding.PeerID,
		PeerRole: binding.PeerRole, PublicKey: binding.PublicKey,
		IssuedAt: binding.IssuedAt.UTC().Format(time.RFC3339Nano),
	})
}

func encodeEntitySeedPhrase(entropy []byte, hasPassphrase bool) (string, error) {
	if len(entropy) != entitySeedEntropyBytes {
		return "", errors.New("invalid Xallet seed entropy")
	}
	payload := make([]byte, entitySeedPhraseBytes)
	payload[0] = entitySeedHeader
	if hasPassphrase {
		payload[0] |= entitySeedPassphrase
	}
	copy(payload[1:1+entitySeedEntropyBytes], entropy)
	checksum := entitySeedPhraseChecksum(payload[:1+entitySeedEntropyBytes])
	copy(payload[1+entitySeedEntropyBytes:], checksum[:])
	return entitySeedWords(payload), nil
}

func decodeEntitySeedPhrase(phrase string, hasPassphrase bool) ([]byte, error) {
	payload, err := entitySeedBytes(phrase)
	if err != nil {
		return nil, err
	}
	if payload[0]&0xf0 != entitySeedHeader || payload[0]&^byte(entitySeedPassphrase|0xf0) != 0 {
		return nil, errors.New("unsupported Xallet recovery phrase version")
	}
	if (payload[0]&entitySeedPassphrase != 0) != hasPassphrase {
		return nil, errors.New("this recovery phrase requires its original recovery-passphrase choice")
	}
	checksum := entitySeedPhraseChecksum(payload[:1+entitySeedEntropyBytes])
	if !hmac.Equal(checksum[:], payload[1+entitySeedEntropyBytes:]) {
		return nil, errors.New("Xallet recovery phrase checksum is invalid")
	}
	return append([]byte(nil), payload[1:1+entitySeedEntropyBytes]...), nil
}

func entitySeedPhraseChecksum(value []byte) [2]byte {
	sum := sha256.Sum256(append([]byte("xallet.seed.v1/phrase-checksum:"), value...))
	return [2]byte{sum[0], sum[1]}
}

func entitySeedWords(payload []byte) string {
	words := make([]string, entitySeedWordCount)
	for index := range words {
		value := uint16(0)
		for bit := 0; bit < 11; bit++ {
			offset := index*11 + bit
			value = value<<1 | uint16((payload[offset/8]>>uint(7-offset%8))&1)
		}
		words[index] = wordlists.English[value]
	}
	return strings.Join(words, " ")
}

func entitySeedBytes(phrase string) ([]byte, error) {
	words := strings.Fields(phrase)
	if len(words) != entitySeedWordCount {
		return nil, errors.New("recovery phrase must contain 24 Xallet words")
	}
	payload := make([]byte, entitySeedPhraseBytes)
	for index, word := range words {
		value, ok := xalletSeedWordIndexes[word]
		if !ok {
			return nil, errors.New("recovery phrase contains an unknown Xallet word")
		}
		for bit := 0; bit < 11; bit++ {
			offset := index*11 + bit
			bitValue := byte((value >> uint(10-bit)) & 1)
			payload[offset/8] |= bitValue << uint(7-offset%8)
		}
	}
	return payload, nil
}

func deriveEntitySeedRoot(entropy []byte, passphrase string) []byte {
	material := append([]byte(nil), entropy...)
	if passphrase != "" {
		saltHash := sha256.Sum256(append([]byte("xallet.seed.v1/passphrase-salt:"), entropy...))
		passphraseKey := argon2.IDKey([]byte(passphrase), saltHash[:16], 3, 64*1024, 1, 32)
		material = append(material, passphraseKey...)
		clearSecurityBytes(passphraseKey)
	}
	mac := hmac.New(sha512.New, []byte("xallet.seed.v1/root"))
	_, _ = mac.Write(material)
	clearSecurityBytes(material)
	return mac.Sum(nil)
}

func deriveEntitySeedKey(seed []byte, branch uint32) ([]byte, error) {
	key, chainCode := slip10Ed25519Master(seed)
	for _, index := range []uint32{entitySeedPurpose, entitySeedEntityIndex, branch} {
		childKey, childChainCode, err := slip10Ed25519HardenedChild(key, chainCode, index)
		if err != nil {
			return nil, err
		}
		clearSecurityBytes(chainCode)
		key, chainCode = childKey, childChainCode
	}
	clearSecurityBytes(chainCode)
	return key, nil
}

func slip10Ed25519Master(seed []byte) ([]byte, []byte) {
	return slip10HMAC([]byte("ed25519 seed"), seed)
}

func slip10Ed25519HardenedChild(parentKey, parentChainCode []byte, index uint32) ([]byte, []byte, error) {
	if len(parentKey) != 32 || len(parentChainCode) != 32 || index >= 1<<31 {
		return nil, nil, errors.New("invalid hardened Xallet seed derivation input")
	}
	data := make([]byte, 37)
	data[0] = 0
	copy(data[1:33], parentKey)
	binary.BigEndian.PutUint32(data[33:], index|(1<<31))
	childKey, childChainCode := slip10HMAC(parentChainCode, data)
	clearSecurityBytes(parentKey)
	return childKey, childChainCode, nil
}

func slip10HMAC(key, data []byte) ([]byte, []byte) {
	mac := hmac.New(sha512.New, key)
	_, _ = mac.Write(data)
	result := mac.Sum(nil)
	return append([]byte(nil), result[:32]...), append([]byte(nil), result[32:]...)
}

func ed25519PublicKey(seed []byte) string {
	privateKey := ed25519.NewKeyFromSeed(seed)
	publicKey := privateKey.Public().(ed25519.PublicKey)
	value := base64.RawURLEncoding.EncodeToString(publicKey)
	clearSecurityBytes(privateKey)
	return value
}

func (c *ControlPlane) EntityRecoveryDescriptor() (EntityRecoveryDescriptor, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return EntityRecoveryDescriptor{}, err
	}
	records, err := c.profileRepository().GetProfileSetup(entity.ID)
	if err != nil {
		return EntityRecoveryDescriptor{}, err
	}
	if records.Seed == nil {
		return EntityRecoveryDescriptor{}, errors.New("this Entity uses legacy recovery material; create a new deterministic Entity to use a recovery seed")
	}
	seed := records.Seed
	return EntityRecoveryDescriptor{Schema: seed.Schema, EntityID: entity.ID, ProfileID: records.Profile.ID, IdentityID: records.Identity.ID, SeedFormat: seed.WordEncoding, Derivation: seed.Derivation, EntityPublicKey: seed.EntityPublicKey, OwnerPublicKey: seed.OwnerPublicKey, Fingerprint: seed.Fingerprint, Coordinator: seed.Coordinator, CreatedAt: seed.CreatedAt}, nil
}
