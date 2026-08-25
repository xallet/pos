package runtime

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

const (
	entityRecoverySchema     = "xallet.entity.recovery.v1"
	entityPassphraseMinBytes = 12
	entityPBKDF2Iterations   = 600000
)

type entityRecoveryPayload struct {
	Entity         Entity    `json:"entity"`
	Profile        Profile   `json:"profile"`
	RecoverySecret string    `json:"recoverySecret"`
	CreatedAt      time.Time `json:"createdAt"`
}

type entitySecurityRecord = packagekernel.EntitySecurityRecord

func normalizeEntityPassphrase(value string) (string, error) {
	if len(value) < entityPassphraseMinBytes {
		return "", fmt.Errorf("entity passphrase must be at least %d characters", entityPassphraseMinBytes)
	}
	return value, nil
}

func deriveEntityPassphraseKey(passphrase string, salt []byte, iterations int) ([]byte, error) {
	return pbkdf2.Key(sha256.New, passphrase, salt, iterations, 32)
}

func entityPassphraseVerifier(key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("xallet.entity.passphrase.verifier.v1"))
	return mac.Sum(nil)
}

func randomSecurityBytes(size int) ([]byte, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return nil, fmt.Errorf("generate security material: %w", err)
	}
	return value, nil
}

func (c *ControlPlane) EntitySecurity() (EntitySecurity, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return EntitySecurity{}, err
	}
	seed, err := c.profileRepository().GetEntitySeed(entity.ID)
	if err == nil {
		return EntitySecurity{SeedConfigured: true, RecoveryKitAvailable: true, SeedFormat: seed.WordEncoding, EntityFingerprint: seed.Fingerprint, UpdatedAt: seed.UpdatedAt}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return EntitySecurity{}, err
	}
	value, err := c.profileRepository().GetEntitySecurity(entity.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return EntitySecurity{}, nil
	}
	if err != nil {
		return EntitySecurity{}, err
	}
	return EntitySecurity{LegacyRecoveryAvailable: true, UpdatedAt: value.UpdatedAt}, nil
}

func (c *ControlPlane) ExportEntityRecoveryBundle(passphrase string) (EntityRecoveryBundle, error) {
	passphrase, err := normalizeEntityPassphrase(passphrase)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	entity, err := c.GetEntity()
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	profile, err := c.profileRepository().GetProfile(entity.ID)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	record, err := c.profileRepository().GetEntitySecurity(entity.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return EntityRecoveryBundle{}, errors.New("Entity passphrase has not been configured")
		}
		return EntityRecoveryBundle{}, err
	}
	key, err := deriveEntityPassphraseKey(passphrase, record.PassphraseSalt, record.KDFIterations)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	defer clearSecurityBytes(key)
	if subtle.ConstantTimeCompare(entityPassphraseVerifier(key), record.PassphraseVerifier) != 1 {
		return EntityRecoveryBundle{}, errors.New("Entity passphrase is incorrect")
	}
	recoverySecret, err := decryptRecoverySecret(key, entity.ID, record.RecoverySecretCipher, record.RecoverySecretNonce)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	defer clearSecurityBytes(recoverySecret)
	return encryptEntityRecoveryBundle(entity, profile, recoverySecret, passphrase, record.PassphraseSalt, record.KDFIterations, c.now())
}

// ImportEntityRecoveryBundle restores an Entity into an empty local control
// plane. The portable file proves recovery-secret possession only after its
// passphrase decrypts successfully; it never restores an Identity passkey,
// whose private key remains with the user's authenticator.
func (c *ControlPlane) ImportEntityRecoveryBundle(bundle EntityRecoveryBundle, passphrase, identityLabel string) (ProfileSetup, error) {
	if _, err := c.GetEntity(); err == nil {
		return ProfileSetup{}, errors.New("this Xallet already has an Entity; recovery import will not replace it")
	} else if !errors.Is(err, ErrControlPlaneNotConfigured) {
		return ProfileSetup{}, err
	}
	passphrase, err := normalizeEntityPassphrase(passphrase)
	if err != nil {
		return ProfileSetup{}, err
	}
	payload, salt, iterations, err := decryptEntityRecoveryBundle(bundle, passphrase)
	if err != nil {
		return ProfileSetup{}, err
	}
	if payload.Entity.ID == "" || payload.Profile.ID == "" || payload.Profile.EntityID != payload.Entity.ID || payload.Entity.ID != bundle.EntityID {
		return ProfileSetup{}, errors.New("Entity recovery file is invalid")
	}
	recoverySecret, err := base64.RawURLEncoding.DecodeString(payload.RecoverySecret)
	if err != nil || len(recoverySecret) != 32 {
		return ProfileSetup{}, errors.New("Entity recovery file has invalid recovery material")
	}
	defer clearSecurityBytes(recoverySecret)
	key, err := deriveEntityPassphraseKey(passphrase, salt, iterations)
	if err != nil {
		return ProfileSetup{}, err
	}
	defer clearSecurityBytes(key)
	recoverySecretCipher, recoverySecretNonce, err := encryptRecoverySecret(key, payload.Entity.ID, recoverySecret)
	if err != nil {
		return ProfileSetup{}, err
	}
	now := c.now()
	identityLabel = strings.TrimSpace(identityLabel)
	if identityLabel == "" {
		identityLabel = "Recovered owner"
	}
	identity := ProfileIdentity{ID: routingID("identity"), EntityID: payload.Entity.ID, Kind: ProfileIdentityPerson, Label: identityLabel, Status: "active", CreatedAt: now, UpdatedAt: now}
	recoveryHash := sha256.Sum256(recoverySecret)
	if err := c.profileRepository().PutProfileSetup(packagekernel.ProfileRecordSet{
		CreateEntity: true,
		Entity:       Entity{ID: payload.Entity.ID, DisplayName: payload.Entity.DisplayName, Status: EntityActive, CreatedAt: payload.Entity.CreatedAt, UpdatedAt: now},
		Profile:      Profile{ID: payload.Profile.ID, EntityID: payload.Entity.ID, DisplayName: payload.Profile.DisplayName, Status: "active", CreatedAt: payload.Profile.CreatedAt, UpdatedAt: now},
		Identity:     identity,
		Membership:   ProfileIdentityMembership{ProfileID: payload.Profile.ID, IdentityID: identity.ID, Role: ProfileIdentityOwner, CreatedAt: now},
		Security: &packagekernel.EntitySecurityRecord{
			EntityID: payload.Entity.ID, PassphraseSalt: salt, PassphraseVerifier: entityPassphraseVerifier(key), RecoverySecretHash: recoveryHash[:], RecoverySecretCipher: recoverySecretCipher, RecoverySecretNonce: recoverySecretNonce, KDFIterations: iterations, CreatedAt: now, UpdatedAt: now,
		},
	}); err != nil {
		return ProfileSetup{}, err
	}
	setup, err := c.ProfileSetup()
	if err != nil {
		return ProfileSetup{}, err
	}
	c.audit(payload.Entity.ID, "ENTITY_RECOVERED", payload.Entity.ID, map[string]any{"identityId": identity.ID})
	return setup, nil
}

func decryptEntityRecoveryBundle(bundle EntityRecoveryBundle, passphrase string) (entityRecoveryPayload, []byte, int, error) {
	if bundle.Schema != entityRecoverySchema || bundle.KDF.Algorithm != "pbkdf2-sha256" || bundle.Cipher.Algorithm != "aes-256-gcm" || bundle.KDF.Iterations < 100000 || bundle.EntityID == "" {
		return entityRecoveryPayload{}, nil, 0, errors.New("unsupported Entity recovery file")
	}
	salt, err := base64.RawURLEncoding.DecodeString(bundle.KDF.Salt)
	if err != nil || len(salt) < 16 {
		return entityRecoveryPayload{}, nil, 0, errors.New("Entity recovery file has invalid passphrase settings")
	}
	nonce, err := base64.RawURLEncoding.DecodeString(bundle.Cipher.Nonce)
	if err != nil {
		return entityRecoveryPayload{}, nil, 0, errors.New("Entity recovery file has invalid nonce")
	}
	ciphertext, err := base64.RawURLEncoding.DecodeString(bundle.Cipher.Ciphertext)
	if err != nil {
		return entityRecoveryPayload{}, nil, 0, errors.New("Entity recovery file has invalid cipher text")
	}
	key, err := deriveEntityPassphraseKey(passphrase, salt, bundle.KDF.Iterations)
	if err != nil {
		return entityRecoveryPayload{}, nil, 0, err
	}
	defer clearSecurityBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return entityRecoveryPayload{}, nil, 0, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return entityRecoveryPayload{}, nil, 0, err
	}
	payloadBytes, err := aead.Open(nil, nonce, ciphertext, []byte(entityRecoverySchema+":"+bundle.EntityID))
	if err != nil {
		return entityRecoveryPayload{}, nil, 0, errors.New("Entity recovery passphrase is incorrect or the file was changed")
	}
	var payload entityRecoveryPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return entityRecoveryPayload{}, nil, 0, errors.New("Entity recovery file is invalid")
	}
	return payload, salt, bundle.KDF.Iterations, nil
}

func encryptEntityRecoveryBundle(entity Entity, profile Profile, recoverySecret []byte, passphrase string, salt []byte, iterations int, createdAt time.Time) (EntityRecoveryBundle, error) {
	key, err := deriveEntityPassphraseKey(passphrase, salt, iterations)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	defer clearSecurityBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	nonce, err := randomSecurityBytes(aead.NonceSize())
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	payload, err := json.Marshal(entityRecoveryPayload{Entity: entity, Profile: profile, RecoverySecret: base64.RawURLEncoding.EncodeToString(recoverySecret), CreatedAt: createdAt})
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	ciphertext := aead.Seal(nil, nonce, payload, []byte(entityRecoverySchema+":"+entity.ID))
	bundle := EntityRecoveryBundle{Schema: entityRecoverySchema, EntityID: entity.ID, CreatedAt: createdAt}
	bundle.KDF.Algorithm, bundle.KDF.Iterations, bundle.KDF.Salt = "pbkdf2-sha256", iterations, base64.RawURLEncoding.EncodeToString(salt)
	bundle.Cipher.Algorithm, bundle.Cipher.Nonce, bundle.Cipher.Ciphertext = "aes-256-gcm", base64.RawURLEncoding.EncodeToString(nonce), base64.RawURLEncoding.EncodeToString(ciphertext)
	return bundle, nil
}

func clearSecurityBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

func encryptRecoverySecret(key []byte, entityID string, secret []byte) ([]byte, []byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce, err := randomSecurityBytes(aead.NonceSize())
	if err != nil {
		return nil, nil, err
	}
	return aead.Seal(nil, nonce, secret, []byte("xallet.entity.recovery-secret.v1:"+entityID)), nonce, nil
}

func decryptRecoverySecret(key []byte, entityID string, ciphertext, nonce []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, nonce, ciphertext, []byte("xallet.entity.recovery-secret.v1:"+entityID))
}

func entityPassphraseProvided(value string) bool { return strings.TrimSpace(value) != "" }
