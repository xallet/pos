package runtime

import (
	"database/sql"
	"errors"
	"strings"
)

func (c *ControlPlane) EstablishProfile(input ProfileSetupInput) (ProfileSetup, error) {
	input.Profile.ID = strings.TrimSpace(input.Profile.ID)
	input.Profile.DisplayName = strings.TrimSpace(input.Profile.DisplayName)
	input.Identity.ID = strings.TrimSpace(input.Identity.ID)
	input.Identity.Label = strings.TrimSpace(input.Identity.Label)
	if input.Profile.DisplayName == "" {
		return ProfileSetup{}, errors.New("profile displayName is required")
	}
	if input.Identity.Kind == "" {
		input.Identity.Kind = ProfileIdentityPerson
	}
	if input.Identity.Kind != ProfileIdentityPerson && input.Identity.Kind != ProfileIdentityRecovery && input.Identity.Kind != ProfileIdentityDelegate {
		return ProfileSetup{}, errors.New("identity kind must be person, recovery, or delegate")
	}
	if input.Identity.Label == "" {
		input.Identity.Label = input.Profile.DisplayName
	}
	if input.Profile.ID == "" {
		input.Profile.ID = routingID("profile")
	}
	if input.Identity.ID == "" {
		input.Identity.ID = routingID("identity")
	}

	tx, err := c.db.Begin()
	if err != nil {
		return ProfileSetup{}, err
	}
	defer tx.Rollback()
	now := timeText(c.now())
	entity, err := entityFrom(tx)
	entityCreated := false
	if errors.Is(err, ErrControlPlaneNotConfigured) {
		entityCreated = true
		entity = Entity{ID: routingID("entity"), DisplayName: input.Profile.DisplayName, Status: EntityActive}
		if _, err = tx.Exec(`INSERT INTO entities(id,display_name,coordinator_node_id,status,created_at,updated_at) VALUES(?,?,?,?,?,?)`, entity.ID, entity.DisplayName, "", entity.Status, now, now); err != nil {
			return ProfileSetup{}, err
		}
	} else if err != nil {
		return ProfileSetup{}, err
	}
	if _, err = tx.Exec(`INSERT INTO profiles(id,entity_id,display_name,status,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(entity_id) DO UPDATE SET display_name=excluded.display_name,updated_at=excluded.updated_at`, input.Profile.ID, entity.ID, input.Profile.DisplayName, "active", now, now); err != nil {
		return ProfileSetup{}, err
	}
	profile, err := profileFrom(tx, entity.ID)
	if err != nil {
		return ProfileSetup{}, err
	}
	if _, err = tx.Exec(`INSERT INTO profile_identities(id,entity_id,kind,label,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET kind=excluded.kind,label=excluded.label,status=excluded.status,updated_at=excluded.updated_at`, input.Identity.ID, entity.ID, input.Identity.Kind, input.Identity.Label, "active", now, now); err != nil {
		return ProfileSetup{}, err
	}
	if _, err = tx.Exec(`INSERT INTO profile_identity_memberships(profile_id,identity_id,role,created_at) VALUES(?,?,?,?) ON CONFLICT(profile_id,identity_id) DO UPDATE SET role=excluded.role`, profile.ID, input.Identity.ID, ProfileIdentityOwner, now); err != nil {
		return ProfileSetup{}, err
	}
	securityRecord, securityErr := entitySecurityFrom(tx, entity.ID)
	if errors.Is(securityErr, sql.ErrNoRows) {
		if !entityPassphraseProvided(input.Security.Passphrase) {
			if entityCreated {
				return ProfileSetup{}, errors.New("an Entity passphrase is required to create local recovery material")
			}
			return ProfileSetup{}, errors.New("an Entity passphrase is required to secure this existing Entity")
		}
		if _, _, securityErr = c.establishEntitySecurity(tx, entity, profile, input.Security.Passphrase, c.now()); securityErr != nil {
			return ProfileSetup{}, securityErr
		}
	} else if securityErr != nil {
		return ProfileSetup{}, securityErr
	} else if entityPassphraseProvided(input.Security.Passphrase) {
		return ProfileSetup{}, errors.New("Entity passphrase is already configured; use a security action to rotate it")
	} else {
		_ = securityRecord
	}
	if err = tx.Commit(); err != nil {
		return ProfileSetup{}, err
	}
	setup, err := c.ProfileSetup()
	if err != nil {
		return ProfileSetup{}, err
	}
	if entityPassphraseProvided(input.Security.Passphrase) {
		bundle, bundleErr := c.ExportEntityRecoveryBundle(input.Security.Passphrase)
		if bundleErr != nil {
			return ProfileSetup{}, bundleErr
		}
		setup.RecoveryBundle = &bundle
	}
	c.audit(entity.ID, "PROFILE_ESTABLISHED", profile.ID, map[string]any{"identityId": setup.Identity.ID})
	c.control("PROFILE_ESTABLISHED", profile.ID, map[string]any{"identityId": setup.Identity.ID})
	return setup, nil
}

func (c *ControlPlane) ProfileSetup() (ProfileSetup, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return ProfileSetup{}, err
	}
	profile, err := profileFrom(c.db, entity.ID)
	if err != nil {
		return ProfileSetup{}, err
	}
	var identity ProfileIdentity
	var membership ProfileIdentityMembership
	var created, updated, membershipCreated string
	err = c.db.QueryRow(`SELECT i.id,i.entity_id,i.kind,i.label,i.status,i.created_at,i.updated_at,m.profile_id,m.role,m.created_at FROM profile_identity_memberships m JOIN profile_identities i ON i.id=m.identity_id WHERE m.profile_id=? ORDER BY CASE m.role WHEN 'owner' THEN 0 ELSE 1 END,i.created_at LIMIT 1`, profile.ID).Scan(&identity.ID, &identity.EntityID, &identity.Kind, &identity.Label, &identity.Status, &created, &updated, &membership.ProfileID, &membership.Role, &membershipCreated)
	if errors.Is(err, sql.ErrNoRows) {
		return ProfileSetup{}, ErrControlPlaneNotConfigured
	}
	if err != nil {
		return ProfileSetup{}, err
	}
	identity.CreatedAt, identity.UpdatedAt = parseTime(created), parseTime(updated)
	membership.IdentityID, membership.CreatedAt = identity.ID, parseTime(membershipCreated)
	security, err := c.EntitySecurity()
	if err != nil {
		return ProfileSetup{}, err
	}
	return ProfileSetup{Entity: entity, Profile: profile, Identity: identity, Role: membership, Security: security}, nil
}

type profileQuerier interface{ QueryRow(string, ...any) *sql.Row }

func entityFrom(db profileQuerier) (Entity, error) {
	var value Entity
	var created, updated string
	err := db.QueryRow(`SELECT id,display_name,coordinator_node_id,status,created_at,updated_at FROM entities LIMIT 1`).Scan(&value.ID, &value.DisplayName, &value.CoordinatorNodeID, &value.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Entity{}, ErrControlPlaneNotConfigured
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, err
}

func profileFrom(db profileQuerier, entityID string) (Profile, error) {
	var value Profile
	var created, updated string
	err := db.QueryRow(`SELECT id,entity_id,display_name,status,created_at,updated_at FROM profiles WHERE entity_id=?`, entityID).Scan(&value.ID, &value.EntityID, &value.DisplayName, &value.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, ErrControlPlaneNotConfigured
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, err
}
