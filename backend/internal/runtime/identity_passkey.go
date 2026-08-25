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

	packagekernel "github.com/akive/xallet/backend/kernel"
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
	identity, err := c.profileRepository().GetActiveProfileIdentity(entity.ID, identityID)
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
	records, err := c.passkeyRepository().ListPasskeyCredentials(identityID)
	if err != nil {
		return nil, err
	}
	values := make([]webauthn.Credential, 0, len(records))
	for _, record := range records {
		var credential webauthn.Credential
		if err := json.Unmarshal(record.Credential, &credential); err != nil {
			return nil, fmt.Errorf("decode stored passkey: %w", err)
		}
		values = append(values, credential)
	}
	return values, nil
}

func (c *ControlPlane) IdentityPasskeyCount(identityID string) (int, error) {
	return c.passkeyRepository().CountPasskeyCredentials(identityID)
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
	return c.passkeyRepository().SavePasskeyCeremony(packagekernel.PasskeyCeremonyRecord{ID: id, IdentityID: identityID, Purpose: purpose, Session: body, ExpiresAt: expiresAt, CreatedAt: now})
}

func (c *ControlPlane) consumePasskeyCeremony(id, purpose string) (passkeyCeremony, error) {
	record, err := c.passkeyRepository().ConsumePasskeyCeremony(id, purpose, c.now())
	if errors.Is(err, sql.ErrNoRows) {
		return passkeyCeremony{}, ErrRoutingResourceNotFound
	}
	if err != nil {
		return passkeyCeremony{}, err
	}
	var value passkeyCeremony
	if err := json.Unmarshal(record.Session, &value.Session); err != nil {
		return passkeyCeremony{}, err
	}
	value.ID, value.IdentityID, value.Purpose, value.ExpiresAt = record.ID, record.IdentityID, record.Purpose, record.ExpiresAt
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
	if err := c.passkeyRepository().PutPasskeyCredential(packagekernel.PasskeyCredentialRecord{ID: value.ID, IdentityID: value.IdentityID, Label: value.Label, Credential: body, CreatedAt: value.CreatedAt}); err != nil {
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
	updated, err := c.passkeyRepository().TouchPasskeyCredential(id, identityID, body, now)
	if err != nil {
		return err
	}
	if !updated {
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
	if err := c.passkeyRepository().CreateIdentitySession(packagekernel.IdentitySessionRecord{ID: routingID("identity-session"), IdentityID: identityID, TokenHash: hash[:], ExpiresAt: value.ExpiresAt, CreatedAt: now, LastUsedAt: now}); err != nil {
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
	authorized, err := c.passkeyRepository().AuthorizeIdentitySession(hash[:], now)
	if err != nil {
		return false
	}
	return authorized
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
