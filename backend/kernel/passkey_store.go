package kernel

import "time"

// PasskeyCredentialRecord stores opaque authenticator material. WebAuthn
// parsing and verification remain runtime-specific; the kernel boundary never
// depends on the provider library's credential type.
type PasskeyCredentialRecord struct {
	ID         string     `json:"id"`
	IdentityID string     `json:"identityId"`
	Label      string     `json:"label"`
	Credential []byte     `json:"-"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	DisabledAt *time.Time `json:"disabledAt,omitempty"`
}

// PasskeyCeremonyRecord contains opaque WebAuthn session state until the
// runtime finishes registration or authentication. Consumption is atomic so a
// ceremony cannot be replayed.
type PasskeyCeremonyRecord struct {
	ID         string    `json:"id"`
	IdentityID string    `json:"identityId"`
	Purpose    string    `json:"purpose"`
	Session    []byte    `json:"-"`
	ExpiresAt  time.Time `json:"expiresAt"`
	CreatedAt  time.Time `json:"createdAt"`
}

// IdentitySessionRecord stores only the hash of a bearer session token.
type IdentitySessionRecord struct {
	ID         string    `json:"id"`
	IdentityID string    `json:"identityId"`
	TokenHash  []byte    `json:"-"`
	ExpiresAt  time.Time `json:"expiresAt"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

// PasskeyStore is the durable boundary for identity authenticator state.
// Cryptographic verification, label policy, and public session responses stay
// in the runtime; this contract stores opaque bytes and atomic lifecycle data.
type PasskeyStore interface {
	ListPasskeyCredentials(identityID string) ([]PasskeyCredentialRecord, error)
	CountPasskeyCredentials(identityID string) (int, error)
	PutPasskeyCredential(PasskeyCredentialRecord) error
	TouchPasskeyCredential(id, identityID string, credential []byte, now time.Time) (bool, error)

	SavePasskeyCeremony(PasskeyCeremonyRecord) error
	ConsumePasskeyCeremony(id, purpose string, now time.Time) (PasskeyCeremonyRecord, error)

	CreateIdentitySession(IdentitySessionRecord) error
	AuthorizeIdentitySession(tokenHash []byte, now time.Time) (bool, error)
}
