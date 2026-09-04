package runtime

import (
	"database/sql"
	"encoding/json"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteProfileStore owns the profile aggregate transaction. It deliberately
// accepts only public identity and seed metadata; recovery secrets remain in
// the runtime's recovery implementation.
type sqliteProfileStore struct {
	db *sql.DB
}

var _ packagekernel.ProfileStore = (*sqliteProfileStore)(nil)

func (c *ControlPlane) profileRepository() packagekernel.ProfileStore {
	if c.profileStore != nil {
		return c.profileStore
	}
	return &sqliteProfileStore{db: c.db}
}

func (s *sqliteProfileStore) GetProfile(entityID string) (packagekernel.Profile, error) {
	return profileFrom(s.db, entityID)
}

func (s *sqliteProfileStore) GetActiveProfileIdentity(entityID, identityID string) (packagekernel.ProfileIdentity, error) {
	var value packagekernel.ProfileIdentity
	var created, updated string
	err := s.db.QueryRow(
		`SELECT id,entity_id,kind,label,status,created_at,updated_at FROM profile_identities WHERE id=? AND entity_id=? AND status='active'`,
		identityID, entityID,
	).Scan(&value.ID, &value.EntityID, &value.Kind, &value.Label, &value.Status, &created, &updated)
	if err != nil {
		return value, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (s *sqliteProfileStore) GetProfileSetup(entityID string) (packagekernel.ProfileRecordSet, error) {
	entity, err := entityFrom(s.db)
	if err != nil || entity.ID != entityID {
		return packagekernel.ProfileRecordSet{}, err
	}
	profile, err := s.GetProfile(entityID)
	if err != nil {
		return packagekernel.ProfileRecordSet{}, err
	}
	var identity packagekernel.ProfileIdentity
	var membership packagekernel.ProfileIdentityMembership
	var identityCreated, identityUpdated, membershipCreated string
	err = s.db.QueryRow(`SELECT i.id,i.entity_id,i.kind,i.label,i.status,i.created_at,i.updated_at,m.profile_id,m.role,m.created_at FROM profile_identity_memberships m JOIN profile_identities i ON i.id=m.identity_id WHERE m.profile_id=? ORDER BY CASE m.role WHEN 'owner' THEN 0 ELSE 1 END,i.created_at LIMIT 1`, profile.ID).Scan(&identity.ID, &identity.EntityID, &identity.Kind, &identity.Label, &identity.Status, &identityCreated, &identityUpdated, &membership.ProfileID, &membership.Role, &membershipCreated)
	if err != nil {
		return packagekernel.ProfileRecordSet{}, err
	}
	identity.CreatedAt, identity.UpdatedAt = parseTime(identityCreated), parseTime(identityUpdated)
	membership.IdentityID, membership.CreatedAt = identity.ID, parseTime(membershipCreated)
	result := packagekernel.ProfileRecordSet{Entity: entity, Profile: profile, Identity: identity, Membership: membership}
	if seed, seedErr := s.GetEntitySeed(entityID); seedErr == nil {
		result.Seed = &seed
	} else if seedErr != sql.ErrNoRows {
		return packagekernel.ProfileRecordSet{}, seedErr
	}
	return result, nil
}

func (s *sqliteProfileStore) GetEntitySeed(entityID string) (packagekernel.EntitySeedRecord, error) {
	var value packagekernel.EntitySeedRecord
	var coordinator, created, updated string
	err := s.db.QueryRow(`SELECT entity_id,schema,word_encoding,word_count,derivation,entity_public_key,owner_public_key,fingerprint,coordinator_binding,created_at,updated_at FROM entity_seeds WHERE entity_id=?`, entityID).Scan(&value.EntityID, &value.Schema, &value.WordEncoding, &value.WordCount, &value.Derivation, &value.EntityPublicKey, &value.OwnerPublicKey, &value.Fingerprint, &coordinator, &created, &updated)
	if err != nil {
		return value, err
	}
	if coordinator != "" && coordinator != "{}" {
		var binding packagekernel.EntityPeerAuthorityBinding
		if err := json.Unmarshal([]byte(coordinator), &binding); err != nil {
			return value, err
		}
		value.Coordinator = &binding
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (s *sqliteProfileStore) GetEntitySecurity(entityID string) (packagekernel.EntitySecurityRecord, error) {
	var value packagekernel.EntitySecurityRecord
	var created, updated string
	err := s.db.QueryRow(`SELECT entity_id,passphrase_salt,passphrase_verifier,recovery_secret_hash,recovery_secret_cipher,recovery_secret_nonce,kdf_iterations,created_at,updated_at FROM entity_security WHERE entity_id=?`, entityID).Scan(&value.EntityID, &value.PassphraseSalt, &value.PassphraseVerifier, &value.RecoverySecretHash, &value.RecoverySecretCipher, &value.RecoverySecretNonce, &value.KDFIterations, &created, &updated)
	if err != nil {
		return value, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (s *sqliteProfileStore) PutProfileSetup(value packagekernel.ProfileRecordSet) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if value.CreateEntity {
		if _, err := tx.Exec(`INSERT INTO entities(id,display_name,coordinator_node_id,status,created_at,updated_at) VALUES(?,?,?,?,?,?)`, value.Entity.ID, value.Entity.DisplayName, value.Entity.CoordinatorNodeID, value.Entity.Status, timeText(value.Entity.CreatedAt), timeText(value.Entity.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO profiles(id,entity_id,display_name,status,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(entity_id) DO UPDATE SET display_name=excluded.display_name,updated_at=excluded.updated_at`, value.Profile.ID, value.Profile.EntityID, value.Profile.DisplayName, value.Profile.Status, timeText(value.Profile.CreatedAt), timeText(value.Profile.UpdatedAt)); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO profile_identities(id,entity_id,kind,label,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET kind=excluded.kind,label=excluded.label,status=excluded.status,updated_at=excluded.updated_at`, value.Identity.ID, value.Identity.EntityID, value.Identity.Kind, value.Identity.Label, value.Identity.Status, timeText(value.Identity.CreatedAt), timeText(value.Identity.UpdatedAt)); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO profile_identity_memberships(profile_id,identity_id,role,created_at) VALUES(?,?,?,?) ON CONFLICT(profile_id,identity_id) DO UPDATE SET role=excluded.role`, value.Membership.ProfileID, value.Membership.IdentityID, value.Membership.Role, timeText(value.Membership.CreatedAt)); err != nil {
		return err
	}
	if value.Seed != nil {
		seed := value.Seed
		if _, err := tx.Exec(`INSERT INTO entity_seeds(entity_id,schema,word_encoding,word_count,derivation,entity_public_key,owner_public_key,fingerprint,coordinator_binding,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, seed.EntityID, seed.Schema, seed.WordEncoding, seed.WordCount, seed.Derivation, seed.EntityPublicKey, seed.OwnerPublicKey, seed.Fingerprint, jsonText(seed.Coordinator), timeText(seed.CreatedAt), timeText(seed.UpdatedAt)); err != nil {
			return err
		}
	}
	if value.Security != nil {
		security := value.Security
		if _, err := tx.Exec(`INSERT INTO entity_security(entity_id,passphrase_salt,passphrase_verifier,recovery_secret_hash,recovery_secret_cipher,recovery_secret_nonce,kdf_iterations,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, security.EntityID, security.PassphraseSalt, security.PassphraseVerifier, security.RecoverySecretHash, security.RecoverySecretCipher, security.RecoverySecretNonce, security.KDFIterations, timeText(security.CreatedAt), timeText(security.UpdatedAt)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
