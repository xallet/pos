package runtime

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

const passkeyCeremonyLifetime = 5 * time.Minute
const identitySessionLifetime = 12 * time.Hour

// IdentityPasskey is the safe public description of a Profile Identity
// credential. Its WebAuthn public key and attestation material stay private to
// the control plane.
type IdentityPasskey struct {
	ID         string     `json:"id"`
	IdentityID string     `json:"identityId"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

// IdentitySession is returned once after a passkey assertion. The control
// plane persists only its hash; clients must treat Token like any other bearer
// credential and keep it in platform-secure storage.
type IdentitySession struct {
	Token      string    `json:"token"`
	IdentityID string    `json:"identityId"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

type passkeyUser struct {
	id          string
	name        string
	displayName string
	credentials []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte          { return []byte(u.id) }
func (u passkeyUser) WebAuthnName() string        { return u.name }
func (u passkeyUser) WebAuthnDisplayName() string { return u.displayName }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential {
	return append([]webauthn.Credential(nil), u.credentials...)
}

func (s *Server) newPasskeyRelyingParty() (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{
		RPID:                   s.passkeyRPID,
		RPDisplayName:          "Xallet",
		RPOrigins:              append([]string(nil), s.passkeyOrigins...),
		AuthenticatorSelection: s.passkeyAuthenticatorSelection(),
		Timeouts: webauthn.TimeoutsConfig{
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: passkeyCeremonyLifetime},
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: passkeyCeremonyLifetime},
		},
	})
}

func (s *Server) BeginIdentityPasskeyRegistration(identityID string) (string, any, error) {
	control, ok := s.routing()
	if !ok {
		return "", nil, ErrControlPlaneNotConfigured
	}
	user, err := control.passkeyUser(identityID)
	if err != nil {
		return "", nil, err
	}
	relyingParty, err := s.newPasskeyRelyingParty()
	if err != nil {
		return "", nil, err
	}
	options, session, err := relyingParty.BeginRegistration(user, webauthn.WithExclusions(webauthn.Credentials(user.credentials).CredentialDescriptors()))
	if err != nil {
		return "", nil, err
	}
	ceremonyID := routingID("passkey")
	if err := control.savePasskeyCeremony(ceremonyID, identityID, "registration", *session); err != nil {
		return "", nil, err
	}
	return ceremonyID, options, nil
}

func (s *Server) FinishIdentityPasskeyRegistration(ceremonyID, label string, response json.RawMessage) (IdentityPasskey, error) {
	control, ok := s.routing()
	if !ok {
		return IdentityPasskey{}, ErrControlPlaneNotConfigured
	}
	ceremony, err := control.consumePasskeyCeremony(ceremonyID, "registration")
	if err != nil {
		return IdentityPasskey{}, err
	}
	user, err := control.passkeyUser(ceremony.IdentityID)
	if err != nil {
		return IdentityPasskey{}, err
	}
	relyingParty, err := s.newPasskeyRelyingParty()
	if err != nil {
		return IdentityPasskey{}, err
	}
	request, err := passkeyResponseRequest(response)
	if err != nil {
		return IdentityPasskey{}, err
	}
	credential, err := relyingParty.FinishRegistration(user, ceremony.Session, request)
	if err != nil {
		return IdentityPasskey{}, fmt.Errorf("verify passkey registration: %w", err)
	}
	return control.saveIdentityPasskey(ceremony.IdentityID, label, *credential)
}

func (s *Server) BeginIdentityPasskeyAuthentication(identityID string) (string, any, error) {
	control, ok := s.routing()
	if !ok {
		return "", nil, ErrControlPlaneNotConfigured
	}
	user, err := control.passkeyUser(identityID)
	if err != nil {
		return "", nil, err
	}
	relyingParty, err := s.newPasskeyRelyingParty()
	if err != nil {
		return "", nil, err
	}
	options, session, err := relyingParty.BeginLogin(user)
	if err != nil {
		return "", nil, err
	}
	ceremonyID := routingID("passkey")
	if err := control.savePasskeyCeremony(ceremonyID, identityID, "authentication", *session); err != nil {
		return "", nil, err
	}
	return ceremonyID, options, nil
}

func (s *Server) FinishIdentityPasskeyAuthentication(ceremonyID string, response json.RawMessage) (IdentitySession, error) {
	control, ok := s.routing()
	if !ok {
		return IdentitySession{}, ErrControlPlaneNotConfigured
	}
	ceremony, err := control.consumePasskeyCeremony(ceremonyID, "authentication")
	if err != nil {
		return IdentitySession{}, err
	}
	user, err := control.passkeyUser(ceremony.IdentityID)
	if err != nil {
		return IdentitySession{}, err
	}
	relyingParty, err := s.newPasskeyRelyingParty()
	if err != nil {
		return IdentitySession{}, err
	}
	request, err := passkeyResponseRequest(response)
	if err != nil {
		return IdentitySession{}, err
	}
	credential, err := relyingParty.FinishLogin(user, ceremony.Session, request)
	if err != nil {
		return IdentitySession{}, fmt.Errorf("verify passkey authentication: %w", err)
	}
	if err := control.updateIdentityPasskey(ceremony.IdentityID, *credential); err != nil {
		return IdentitySession{}, err
	}
	return control.issueIdentitySession(ceremony.IdentityID)
}

func (c *ControlPlane) passkeyUser(identityID string) (passkeyUser, error) {
	identityID = strings.TrimSpace(identityID)
	entity, err := c.GetEntity()
	if err != nil {
		return passkeyUser{}, err
	}
	var identity ProfileIdentity
	var createdAt, updatedAt string
	err = c.db.QueryRow(`SELECT id,entity_id,kind,label,status,created_at,updated_at FROM profile_identities WHERE id=? AND entity_id=? AND status='active'`, identityID, entity.ID).Scan(&identity.ID, &identity.EntityID, &identity.Kind, &identity.Label, &identity.Status, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return passkeyUser{}, ErrRoutingResourceNotFound
	}
	if err != nil {
		return passkeyUser{}, err
	}
	credentials, err := c.identityPasskeyCredentials(identityID)
	if err != nil {
		return passkeyUser{}, err
	}
	return passkeyUser{id: identity.ID, name: identity.ID, displayName: identity.Label, credentials: credentials}, nil
}

func (c *ControlPlane) identityPasskeyCredentials(identityID string) ([]webauthn.Credential, error) {
	rows, err := c.db.Query(`SELECT credential FROM identity_passkeys WHERE identity_id=? AND disabled_at IS NULL ORDER BY created_at`, identityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []webauthn.Credential{}
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var credential webauthn.Credential
		if err := json.Unmarshal(body, &credential); err != nil {
			return nil, fmt.Errorf("decode stored passkey: %w", err)
		}
		values = append(values, credential)
	}
	return values, rows.Err()
}

func (c *ControlPlane) IdentityPasskeyCount(identityID string) (int, error) {
	var count int
	err := c.db.QueryRow(`SELECT COUNT(*) FROM identity_passkeys WHERE identity_id=? AND disabled_at IS NULL`, identityID).Scan(&count)
	return count, err
}

type passkeyCeremony struct {
	ID         string
	IdentityID string
	Purpose    string
	Session    webauthn.SessionData
	ExpiresAt  time.Time
}

func (c *ControlPlane) savePasskeyCeremony(id, identityID, purpose string, session webauthn.SessionData) error {
	body, err := json.Marshal(session)
	if err != nil {
		return err
	}
	now := c.now()
	expiresAt := session.Expires
	if expiresAt.IsZero() {
		expiresAt = now.Add(passkeyCeremonyLifetime)
	}
	_, err = c.db.Exec(`INSERT INTO identity_passkey_ceremonies(id,identity_id,purpose,session,expires_at,created_at) VALUES(?,?,?,?,?,?)`, id, identityID, purpose, body, timeText(expiresAt), timeText(now))
	return err
}

func (c *ControlPlane) consumePasskeyCeremony(id, purpose string) (passkeyCeremony, error) {
	tx, err := c.db.Begin()
	if err != nil {
		return passkeyCeremony{}, err
	}
	defer tx.Rollback()
	var value passkeyCeremony
	var body []byte
	var expiresAt string
	err = tx.QueryRow(`SELECT id,identity_id,purpose,session,expires_at FROM identity_passkey_ceremonies WHERE id=? AND purpose=?`, id, purpose).Scan(&value.ID, &value.IdentityID, &value.Purpose, &body, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return passkeyCeremony{}, ErrRoutingResourceNotFound
	}
	if err != nil {
		return passkeyCeremony{}, err
	}
	if err := json.Unmarshal(body, &value.Session); err != nil {
		return passkeyCeremony{}, err
	}
	value.ExpiresAt = parseTime(expiresAt)
	if !c.now().Before(value.ExpiresAt) {
		_, _ = tx.Exec(`DELETE FROM identity_passkey_ceremonies WHERE id=?`, id)
		return passkeyCeremony{}, errors.New("passkey ceremony expired")
	}
	if _, err := tx.Exec(`DELETE FROM identity_passkey_ceremonies WHERE id=?`, id); err != nil {
		return passkeyCeremony{}, err
	}
	if err := tx.Commit(); err != nil {
		return passkeyCeremony{}, err
	}
	return value, nil
}

func (c *ControlPlane) saveIdentityPasskey(identityID, label string, credential webauthn.Credential) (IdentityPasskey, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "Passkey"
	}
	body, err := json.Marshal(credential)
	if err != nil {
		return IdentityPasskey{}, err
	}
	value := IdentityPasskey{ID: base64.RawURLEncoding.EncodeToString(credential.ID), IdentityID: identityID, Label: label, CreatedAt: c.now()}
	if _, err := c.db.Exec(`INSERT INTO identity_passkeys(id,identity_id,label,credential,created_at) VALUES(?,?,?,?,?)`, value.ID, value.IdentityID, value.Label, body, timeText(value.CreatedAt)); err != nil {
		return IdentityPasskey{}, err
	}
	entity, err := c.GetEntity()
	if err == nil {
		c.audit(entity.ID, "IDENTITY_PASSKEY_ADDED", identityID, map[string]any{"passkeyId": value.ID})
	}
	return value, nil
}

func (c *ControlPlane) updateIdentityPasskey(identityID string, credential webauthn.Credential) error {
	body, err := json.Marshal(credential)
	if err != nil {
		return err
	}
	id := base64.RawURLEncoding.EncodeToString(credential.ID)
	now := c.now()
	result, err := c.db.Exec(`UPDATE identity_passkeys SET credential=?,last_used_at=? WHERE id=? AND identity_id=? AND disabled_at IS NULL`, body, timeText(now), id, identityID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrRoutingResourceNotFound
	}
	entity, err := c.GetEntity()
	if err == nil {
		c.audit(entity.ID, "IDENTITY_PASSKEY_AUTHENTICATED", identityID, nil)
	}
	return nil
}

func (c *ControlPlane) issueIdentitySession(identityID string) (IdentitySession, error) {
	rawToken, err := randomSecurityBytes(32)
	if err != nil {
		return IdentitySession{}, err
	}
	defer clearSecurityBytes(rawToken)
	now := c.now()
	value := IdentitySession{Token: base64.RawURLEncoding.EncodeToString(rawToken), IdentityID: identityID, ExpiresAt: now.Add(identitySessionLifetime)}
	hash := sha256.Sum256([]byte(value.Token))
	if _, err := c.db.Exec(`INSERT INTO identity_sessions(id,identity_id,token_hash,expires_at,created_at,last_used_at) VALUES(?,?,?,?,?,?)`, routingID("identity-session"), identityID, hash[:], timeText(value.ExpiresAt), timeText(now), timeText(now)); err != nil {
		return IdentitySession{}, err
	}
	return value, nil
}

func (c *ControlPlane) AuthorizeIdentitySession(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	hash := sha256.Sum256([]byte(token))
	now := c.now()
	result, err := c.db.Exec(`UPDATE identity_sessions SET last_used_at=? WHERE token_hash=? AND expires_at>?`, timeText(now), hash[:], timeText(now))
	if err != nil {
		return false
	}
	count, err := result.RowsAffected()
	return err == nil && count == 1
}

func passkeyResponseRequest(response json.RawMessage) (*http.Request, error) {
	if len(response) == 0 || !json.Valid(response) {
		return nil, errors.New("a WebAuthn credential response is required")
	}
	request, err := http.NewRequest(http.MethodPost, "http://xallet.invalid/passkey", bytes.NewReader(response))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	return request, nil
}
