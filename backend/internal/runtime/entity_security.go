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

type entitySecurityRecord struct {
	EntityID             string
	PassphraseSalt       []byte
	PassphraseVerifier   []byte
	RecoverySecretHash   []byte
	RecoverySecretCipher []byte
	RecoverySecretNonce  []byte
	Iterations           int
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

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

func (c *ControlPlane) establishEntitySecurity(tx *sql.Tx, entity Entity, profile Profile, passphrase string, createdAt time.Time) (EntitySecurity, *EntityRecoveryBundle, error) {
	passphrase, err := normalizeEntityPassphrase(passphrase)
	if err != nil {
		return EntitySecurity{}, nil, err
	}
	salt, err := randomSecurityBytes(16)
	if err != nil {
		return EntitySecurity{}, nil, err
	}
	key, err := deriveEntityPassphraseKey(passphrase, salt, entityPBKDF2Iterations)
	if err != nil {
		return EntitySecurity{}, nil, err
	}
	defer clearSecurityBytes(key)
	recoverySecret, err := randomSecurityBytes(32)
	if err != nil {
		return EntitySecurity{}, nil, err
	}
	defer clearSecurityBytes(recoverySecret)
	recoverySecretHash := sha256.Sum256(recoverySecret)
	if err := storeEntitySecurity(tx, entity.ID, key, salt, entityPBKDF2Iterations, recoverySecret, recoverySecretHash[:], createdAt); err != nil {
		return EntitySecurity{}, nil, err
	}
	bundle, err := encryptEntityRecoveryBundle(entity, profile, recoverySecret, passphrase, salt, entityPBKDF2Iterations, createdAt)
	if err != nil {
		return EntitySecurity{}, nil, err
	}
	return EntitySecurity{LegacyRecoveryAvailable: true, UpdatedAt: createdAt}, &bundle, nil
}

func (c *ControlPlane) EntitySecurity() (EntitySecurity, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return EntitySecurity{}, err
	}
	seed, err := entitySeedFrom(c.db, entity.ID)
	if err == nil {
		return EntitySecurity{SeedConfigured: true, RecoveryKitAvailable: true, SeedFormat: seed.WordEncoding, EntityFingerprint: seed.Fingerprint, UpdatedAt: seed.UpdatedAt}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return EntitySecurity{}, err
	}
	value, err := entitySecurityFrom(c.db, entity.ID)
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
	profile, err := profileFrom(c.db, entity.ID)
	if err != nil {
		return EntityRecoveryBundle{}, err
	}
	record, err := entitySecurityFrom(c.db, entity.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return EntityRecoveryBundle{}, errors.New("Entity passphrase has not been configured")
		}
		return EntityRecoveryBundle{}, err
	}
	key, err := deriveEntityPassphraseKey(passphrase, record.PassphraseSalt, record.Iterations)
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
	return encryptEntityRecoveryBundle(entity, profile, recoverySecret, passphrase, record.PassphraseSalt, record.Iterations, c.now())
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
	now := c.now()
	identityLabel = strings.TrimSpace(identityLabel)
	if identityLabel == "" {
		identityLabel = "Recovered owner"
	}
	identity := ProfileIdentity{ID: routingID("identity"), EntityID: payload.Entity.ID, Kind: ProfileIdentityPerson, Label: identityLabel, Status: "active", CreatedAt: now, UpdatedAt: now}
	tx, err := c.db.Begin()
	if err != nil {
		return ProfileSetup{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO entities(id,display_name,coordinator_node_id,status,created_at,updated_at) VALUES(?,?,?,?,?,?)`, payload.Entity.ID, payload.Entity.DisplayName, "", EntityActive, timeText(payload.Entity.CreatedAt), timeText(now)); err != nil {
		return ProfileSetup{}, err
	}
	if _, err := tx.Exec(`INSERT INTO profiles(id,entity_id,display_name,status,created_at,updated_at) VALUES(?,?,?,?,?,?)`, payload.Profile.ID, payload.Entity.ID, payload.Profile.DisplayName, "active", timeText(payload.Profile.CreatedAt), timeText(now)); err != nil {
		return ProfileSetup{}, err
	}
	if _, err := tx.Exec(`INSERT INTO profile_identities(id,entity_id,kind,label,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, identity.ID, identity.EntityID, identity.Kind, identity.Label, identity.Status, timeText(now), timeText(now)); err != nil {
		return ProfileSetup{}, err
	}
	if _, err := tx.Exec(`INSERT INTO profile_identity_memberships(profile_id,identity_id,role,created_at) VALUES(?,?,?,?)`, payload.Profile.ID, identity.ID, ProfileIdentityOwner, timeText(now)); err != nil {
		return ProfileSetup{}, err
	}
	recoveryHash := sha256.Sum256(recoverySecret)
	if err := storeEntitySecurity(tx, payload.Entity.ID, key, salt, iterations, recoverySecret, recoveryHash[:], now); err != nil {
		return ProfileSetup{}, err
	}
	if err := tx.Commit(); err != nil {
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

func storeEntitySecurity(tx *sql.Tx, entityID string, key, salt []byte, iterations int, recoverySecret, recoverySecretHash []byte, createdAt time.Time) error {
	recoverySecretCipher, recoverySecretNonce, err := encryptRecoverySecret(key, entityID, recoverySecret)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO entity_security(entity_id,passphrase_salt,passphrase_verifier,recovery_secret_hash,recovery_secret_cipher,recovery_secret_nonce,kdf_iterations,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, entityID, salt, entityPassphraseVerifier(key), recoverySecretHash, recoverySecretCipher, recoverySecretNonce, iterations, timeText(createdAt), timeText(createdAt))
	return err
}

func entitySecurityFrom(db profileQuerier, entityID string) (entitySecurityRecord, error) {
	var value entitySecurityRecord
	var createdAt, updatedAt string
	err := db.QueryRow(`SELECT entity_id,passphrase_salt,passphrase_verifier,recovery_secret_hash,recovery_secret_cipher,recovery_secret_nonce,kdf_iterations,created_at,updated_at FROM entity_security WHERE entity_id=?`, entityID).Scan(&value.EntityID, &value.PassphraseSalt, &value.PassphraseVerifier, &value.RecoverySecretHash, &value.RecoverySecretCipher, &value.RecoverySecretNonce, &value.Iterations, &createdAt, &updatedAt)
	if err != nil {
		return entitySecurityRecord{}, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(createdAt), parseTime(updatedAt)
	return value, nil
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
