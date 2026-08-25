package runtime

import (
	"database/sql"
	"errors"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqlitePasskeyStore is the runtime persistence adapter for opaque passkey
// credentials, one-shot ceremonies, and hashed identity sessions.
type sqlitePasskeyStore struct {
	db *sql.DB
}

var _ packagekernel.PasskeyStore = (*sqlitePasskeyStore)(nil)

func (c *ControlPlane) passkeyRepository() packagekernel.PasskeyStore {
	if c.passkeyStore != nil {
		return c.passkeyStore
	}
	return &sqlitePasskeyStore{db: c.db}
}

func (s *sqlitePasskeyStore) ListPasskeyCredentials(identityID string) ([]packagekernel.PasskeyCredentialRecord, error) {
	rows, err := s.db.Query(`SELECT id,identity_id,label,credential,created_at,last_used_at,disabled_at FROM identity_passkeys WHERE identity_id=? AND disabled_at IS NULL ORDER BY created_at`, identityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.PasskeyCredentialRecord{}
	for rows.Next() {
		value, err := scanPasskeyCredential(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqlitePasskeyStore) CountPasskeyCredentials(identityID string) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM identity_passkeys WHERE identity_id=? AND disabled_at IS NULL`, identityID).Scan(&count)
	return count, err
}

func (s *sqlitePasskeyStore) PutPasskeyCredential(value packagekernel.PasskeyCredentialRecord) error {
	_, err := s.db.Exec(`INSERT INTO identity_passkeys(id,identity_id,label,credential,created_at,last_used_at,disabled_at) VALUES(?,?,?,?,?,?,?)`, value.ID, value.IdentityID, value.Label, value.Credential, timeText(value.CreatedAt), nullableTimeText(value.LastUsedAt), nullableTimeText(value.DisabledAt))
	return err
}

func (s *sqlitePasskeyStore) TouchPasskeyCredential(id, identityID string, credential []byte, now time.Time) (bool, error) {
	result, err := s.db.Exec(`UPDATE identity_passkeys SET credential=?,last_used_at=? WHERE id=? AND identity_id=? AND disabled_at IS NULL`, credential, timeText(now), id, identityID)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func (s *sqlitePasskeyStore) SavePasskeyCeremony(value packagekernel.PasskeyCeremonyRecord) error {
	_, err := s.db.Exec(`INSERT INTO identity_passkey_ceremonies(id,identity_id,purpose,session,expires_at,created_at) VALUES(?,?,?,?,?,?)`, value.ID, value.IdentityID, value.Purpose, value.Session, timeText(value.ExpiresAt), timeText(value.CreatedAt))
	return err
}

func (s *sqlitePasskeyStore) ConsumePasskeyCeremony(id, purpose string, now time.Time) (packagekernel.PasskeyCeremonyRecord, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return packagekernel.PasskeyCeremonyRecord{}, err
	}
	defer tx.Rollback()
	var value packagekernel.PasskeyCeremonyRecord
	var expiresAt, createdAt string
	err = tx.QueryRow(`SELECT id,identity_id,purpose,session,expires_at,created_at FROM identity_passkey_ceremonies WHERE id=? AND purpose=?`, id, purpose).Scan(&value.ID, &value.IdentityID, &value.Purpose, &value.Session, &expiresAt, &createdAt)
	if err != nil {
		return packagekernel.PasskeyCeremonyRecord{}, err
	}
	value.ExpiresAt, value.CreatedAt = parseTime(expiresAt), parseTime(createdAt)
	if !now.Before(value.ExpiresAt) {
		if _, err := tx.Exec(`DELETE FROM identity_passkey_ceremonies WHERE id=?`, id); err != nil {
			return packagekernel.PasskeyCeremonyRecord{}, err
		}
		if err := tx.Commit(); err != nil {
			return packagekernel.PasskeyCeremonyRecord{}, err
		}
		return packagekernel.PasskeyCeremonyRecord{}, errors.New("passkey ceremony expired")
	}
	if _, err := tx.Exec(`DELETE FROM identity_passkey_ceremonies WHERE id=?`, id); err != nil {
		return packagekernel.PasskeyCeremonyRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return packagekernel.PasskeyCeremonyRecord{}, err
	}
	return value, nil
}

func (s *sqlitePasskeyStore) CreateIdentitySession(value packagekernel.IdentitySessionRecord) error {
	_, err := s.db.Exec(`INSERT INTO identity_sessions(id,identity_id,token_hash,expires_at,created_at,last_used_at) VALUES(?,?,?,?,?,?)`, value.ID, value.IdentityID, value.TokenHash, timeText(value.ExpiresAt), timeText(value.CreatedAt), timeText(value.LastUsedAt))
	return err
}

func (s *sqlitePasskeyStore) AuthorizeIdentitySession(tokenHash []byte, now time.Time) (bool, error) {
	result, err := s.db.Exec(`UPDATE identity_sessions SET last_used_at=? WHERE token_hash=? AND expires_at>?`, timeText(now), tokenHash, timeText(now))
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func scanPasskeyCredential(row interface{ Scan(...any) error }) (packagekernel.PasskeyCredentialRecord, error) {
	var value packagekernel.PasskeyCredentialRecord
	var created string
	var lastUsed, disabled sql.NullString
	err := row.Scan(&value.ID, &value.IdentityID, &value.Label, &value.Credential, &created, &lastUsed, &disabled)
	if err != nil {
		return value, err
	}
	value.CreatedAt = parseTime(created)
	value.LastUsedAt = parseNullableTime(lastUsed)
	value.DisabledAt = parseNullableTime(disabled)
	return value, nil
}
