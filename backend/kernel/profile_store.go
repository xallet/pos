package kernel

import "time"

// EntitySeedRecord contains only public, non-recovery-secret seed metadata.
// Recovery phrases, passphrases, private keys, and encrypted recovery payloads
// do not cross this repository contract.
type EntitySeedRecord struct {
	EntityID        string                      `json:"entityId"`
	Schema          string                      `json:"schema"`
	WordEncoding    string                      `json:"wordEncoding"`
	WordCount       int                         `json:"wordCount"`
	Derivation      string                      `json:"derivation"`
	EntityPublicKey string                      `json:"entityPublicKey"`
	OwnerPublicKey  string                      `json:"ownerPublicKey"`
	Fingerprint     string                      `json:"fingerprint"`
	Coordinator     *EntityPeerAuthorityBinding `json:"coordinator,omitempty"`
	CreatedAt       time.Time                   `json:"createdAt"`
	UpdatedAt       time.Time                   `json:"updatedAt"`
}

// EntitySecurityRecord contains only protected recovery storage material.
// Plaintext phrases, passphrases, derived keys, and decrypted recovery
// secrets never cross the ProfileStore boundary.
type EntitySecurityRecord struct {
	EntityID             string    `json:"entityId"`
	PassphraseSalt       []byte    `json:"passphraseSalt"`
	PassphraseVerifier   []byte    `json:"passphraseVerifier"`
	RecoverySecretHash   []byte    `json:"recoverySecretHash"`
	RecoverySecretCipher []byte    `json:"recoverySecretCipher"`
	RecoverySecretNonce  []byte    `json:"recoverySecretNonce"`
	KDFIterations        int       `json:"kdfIterations"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

// ProfileRecordSet is the durable profile identity aggregate. Security, when
// present, contains only protected recovery storage material. CreateEntity
// controls whether the repository creates the Entity row as part of the same
// transaction as the Profile and managing Identity rows.
type ProfileRecordSet struct {
	CreateEntity bool
	Entity       Entity
	Profile      Profile
	Identity     ProfileIdentity
	Membership   ProfileIdentityMembership
	Seed         *EntitySeedRecord
	Security     *EntitySecurityRecord
}

// ProfileStore is the persistence boundary for the profile-facing identity
// aggregate. Runtime owns recovery derivation, secret handling, policy, and
// audit; the adapter owns the multi-row transaction.
type ProfileStore interface {
	GetProfile(entityID string) (Profile, error)
	GetActiveProfileIdentity(entityID, identityID string) (ProfileIdentity, error)
	GetProfileSetup(entityID string) (ProfileRecordSet, error)
	GetEntitySeed(entityID string) (EntitySeedRecord, error)
	GetEntitySecurity(entityID string) (EntitySecurityRecord, error)
	PutProfileSetup(ProfileRecordSet) error
}
