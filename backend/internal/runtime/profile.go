package runtime

import (
	"database/sql"
	"errors"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

func (c *ControlPlane) EstablishProfile(input ProfileSetupInput) (ProfileSetup, error) {
	input.Profile.ID = strings.TrimSpace(input.Profile.ID)
	input.Profile.DisplayName = strings.TrimSpace(input.Profile.DisplayName)
	input.Identity.ID = strings.TrimSpace(input.Identity.ID)
	input.Identity.Label = strings.TrimSpace(input.Identity.Label)
	if input.Profile.DisplayName == "" {
		input.Profile.DisplayName = "Your Profile"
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
	nowAt := c.now()
	entity, err := c.GetEntity()
	entityCreated := false
	var seedMaterial *entitySeedMaterial
	if errors.Is(err, ErrControlPlaneNotConfigured) {
		entityCreated = true
		material, seedErr := prepareEntitySeed(input.Security)
		if seedErr != nil {
			return ProfileSetup{}, seedErr
		}
		defer material.clear()
		localPeer, identityErr := c.store.LocalIdentity()
		if identityErr != nil {
			return ProfileSetup{}, identityErr
		}
		coordinator, bindingErr := signEntityPeerAuthority(material, localPeer, PeerRoleMain, nowAt)
		if bindingErr != nil {
			return ProfileSetup{}, bindingErr
		}
		seedMaterial = &material
		entity = Entity{ID: material.entityID, DisplayName: input.Profile.DisplayName, CoordinatorNodeID: localPeer.NodeID, Status: EntityActive, CreatedAt: nowAt, UpdatedAt: nowAt}
		input.Profile.ID, input.Identity.ID = material.profileID, material.identityID
		material.coordinator = &coordinator
	} else if err != nil {
		return ProfileSetup{}, err
	} else if strings.TrimSpace(input.Security.RecoveryPhrase) != "" || input.Security.RecoveryPassphrase != "" {
		return ProfileSetup{}, errors.New("this Entity is already established; recovery material cannot replace it")
	}
	if input.Profile.ID == "" {
		input.Profile.ID = routingID("profile")
	}
	if input.Identity.ID == "" {
		input.Identity.ID = routingID("identity")
	}
	profile := Profile{ID: input.Profile.ID, EntityID: entity.ID, DisplayName: input.Profile.DisplayName, Status: "active", CreatedAt: nowAt, UpdatedAt: nowAt}
	identity := ProfileIdentity{ID: input.Identity.ID, EntityID: entity.ID, Kind: input.Identity.Kind, Label: input.Identity.Label, Status: "active", CreatedAt: nowAt, UpdatedAt: nowAt}
	records := packagekernel.ProfileRecordSet{
		CreateEntity: entityCreated,
		Entity:       entity,
		Profile:      profile,
		Identity:     identity,
		Membership:   ProfileIdentityMembership{ProfileID: profile.ID, IdentityID: identity.ID, Role: ProfileIdentityOwner, CreatedAt: nowAt},
	}
	if seedMaterial != nil {
		records.Seed = &packagekernel.EntitySeedRecord{EntityID: entity.ID, Schema: entitySeedSchema, WordEncoding: entitySeedWordEncoding, WordCount: entitySeedWordCount, Derivation: entitySeedDerivation, EntityPublicKey: seedMaterial.entityPublicKey, OwnerPublicKey: seedMaterial.ownerPublicKey, Fingerprint: seedMaterial.fingerprint, Coordinator: seedMaterial.coordinator, CreatedAt: nowAt, UpdatedAt: nowAt}
	}
	if err = c.profileRepository().PutProfileSetup(records); err != nil {
		return ProfileSetup{}, err
	}
	setup, err := c.ProfileSetup()
	if err != nil {
		return ProfileSetup{}, err
	}
	if seedMaterial != nil {
		if seedMaterial.generated {
			setup.RecoverySeed = &EntityRecoverySeed{Schema: entitySeedSchema, Phrase: seedMaterial.phrase, WordCount: entitySeedWordCount, Fingerprint: seedMaterial.fingerprint}
		}
		descriptor, descriptorErr := c.EntityRecoveryDescriptor()
		if descriptorErr != nil {
			return ProfileSetup{}, descriptorErr
		}
		setup.RecoveryDescriptor = &descriptor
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
	records, err := c.profileRepository().GetProfileSetup(entity.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ProfileSetup{}, ErrControlPlaneNotConfigured
	}
	if err != nil {
		return ProfileSetup{}, err
	}
	security, err := c.EntitySecurity()
	if err != nil {
		return ProfileSetup{}, err
	}
	return ProfileSetup{Entity: records.Entity, Profile: records.Profile, Identity: records.Identity, Role: records.Membership, Security: security}, nil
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
