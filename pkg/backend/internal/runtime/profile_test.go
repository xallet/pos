package runtime

import (
	"strings"
	"testing"
	"time"

	packagekernel "github.com/xallet/xallet/kernel"
)

func TestEstablishProfileCreatesDeterministicEntitySeed(t *testing.T) {
	store, control := newRoutingTestStore(t)
	setup, err := control.EstablishProfile(ProfileSetupInput{
		Profile:  ProfileInput{DisplayName: "Ada"},
		Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada's passkey"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if setup.Entity.ID == "" || setup.Profile.EntityID != setup.Entity.ID {
		t.Fatalf("profile must belong to its backing entity: %#v", setup)
	}
	if setup.Identity.EntityID != setup.Entity.ID || setup.Role.Role != ProfileIdentityOwner || setup.Role.IdentityID != setup.Identity.ID {
		t.Fatalf("identity must own the profile: %#v", setup)
	}
	if !setup.Security.SeedConfigured || setup.RecoverySeed == nil || len(strings.Fields(setup.RecoverySeed.Phrase)) != entitySeedWordCount || setup.RecoveryDescriptor == nil {
		t.Fatalf("expected deterministic Entity seed material: %#v", setup)
	}
	if setup.RecoveryDescriptor.EntityID != setup.Entity.ID || setup.RecoveryDescriptor.Fingerprint != setup.RecoverySeed.Fingerprint {
		t.Fatalf("recovery descriptor must identify the derived Entity: %#v", setup.RecoveryDescriptor)
	}
	localPeer, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	binding := setup.RecoveryDescriptor.Coordinator
	if setup.Entity.CoordinatorNodeID != localPeer.NodeID || binding == nil ||
		binding.PeerID != localPeer.NodeID || binding.PublicKey != localPeer.PublicKey ||
		verifyEntityPeerAuthority(*binding, setup.RecoveryDescriptor.EntityPublicKey) != nil {
		t.Fatalf("Entity authority must bind the local Main peer: entity=%#v binding=%#v", setup.Entity, binding)
	}
	descriptor, err := control.EntityRecoveryDescriptor()
	if err != nil || descriptor.EntityID != setup.Entity.ID || descriptor.EntityPublicKey == "" {
		t.Fatalf("export recovery descriptor: %#v, %v", descriptor, err)
	}
	loaded, err := control.ProfileSetup()
	if err != nil || loaded.Profile.ID != setup.Profile.ID || loaded.Identity.ID != setup.Identity.ID {
		t.Fatalf("profile setup did not persist: %#v, %v", loaded, err)
	}
	for _, event := range store.ListControlEvents("", 20) {
		if event.Kind != packagekernel.ControlEventProfileEstablished {
			continue
		}
		if event.EntityID != setup.Entity.ID || event.Payload["identityId"] != setup.Identity.ID {
			t.Fatalf("profile control event is not Entity-scoped: %+v", event)
		}
		return
	}
	t.Fatal("profile establishment did not emit a control event")
}

func TestEstablishProfileUsesNeutralNameUntilUserRenamesIt(t *testing.T) {
	_, control := newRoutingTestStore(t)
	setup, err := control.EstablishProfile(ProfileSetupInput{})
	if err != nil {
		t.Fatal(err)
	}
	if setup.Profile.DisplayName != "Your Profile" || setup.Entity.DisplayName != "Your Profile" {
		t.Fatalf("expected neutral initial naming: %#v", setup)
	}
}

func TestRecoveryPhraseRestoresSameEntity(t *testing.T) {
	sourceStore, source := newRoutingTestStore(t)
	setup, err := source.EstablishProfile(ProfileSetupInput{
		Profile:  ProfileInput{DisplayName: "Ada"},
		Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada's first passkey"},
	})
	if err != nil {
		t.Fatal(err)
	}
	recoveredStore, recovered := newRoutingTestStore(t)
	result, err := recovered.EstablishProfile(ProfileSetupInput{
		Profile:  ProfileInput{DisplayName: "Ada"},
		Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada's recovered owner"},
		Security: EntitySecurityInput{RecoveryPhrase: setup.RecoverySeed.Phrase},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Entity.ID != setup.Entity.ID || result.Profile.ID != setup.Profile.ID || result.Identity.ID != setup.Identity.ID || result.RecoverySeed != nil {
		t.Fatalf("unexpected recovered Entity setup: %#v", result)
	}
	sourcePeer, _ := sourceStore.LocalIdentity()
	recoveredPeer, _ := recoveredStore.LocalIdentity()
	if sourcePeer.NodeID == recoveredPeer.NodeID || result.RecoveryDescriptor == nil || result.RecoveryDescriptor.Coordinator == nil ||
		result.RecoveryDescriptor.Coordinator.PeerID != recoveredPeer.NodeID ||
		verifyEntityPeerAuthority(*result.RecoveryDescriptor.Coordinator, result.RecoveryDescriptor.EntityPublicKey) != nil {
		t.Fatalf("recovery must issue a fresh valid coordinator binding: %#v", result.RecoveryDescriptor)
	}
	if _, err := recovered.EstablishProfile(ProfileSetupInput{Profile: ProfileInput{DisplayName: "Another"}, Security: EntitySecurityInput{RecoveryPhrase: setup.RecoverySeed.Phrase}}); err == nil {
		t.Fatal("recovery import must not replace an established Entity")
	}
}

func TestRecoveryPhraseRejectsInvalidPhrase(t *testing.T) {
	_, control := newRoutingTestStore(t)
	_, err := control.EstablishProfile(ProfileSetupInput{Profile: ProfileInput{DisplayName: "Ada"}, Security: EntitySecurityInput{RecoveryPhrase: "not a valid xallet recovery phrase"}})
	if err == nil {
		t.Fatal("expected malformed recovery phrase to be rejected")
	}
}

func TestRecoveryPhraseRejectsChecksumChange(t *testing.T) {
	created, err := prepareEntitySeed(EntitySecurityInput{})
	if err != nil {
		t.Fatal(err)
	}
	defer created.clear()
	words := strings.Fields(created.phrase)
	if words[len(words)-1] == "zoo" {
		words[len(words)-1] = "ability"
	} else {
		words[len(words)-1] = "zoo"
	}
	if _, err := prepareEntitySeed(EntitySecurityInput{RecoveryPhrase: strings.Join(words, " ")}); err == nil {
		t.Fatal("expected changed recovery phrase to fail its checksum")
	}
}

func TestRecoveryPassphraseIsPartOfSeedRecovery(t *testing.T) {
	created, err := prepareEntitySeed(EntitySecurityInput{RecoveryPassphrase: "separate recovery passphrase"})
	if err != nil {
		t.Fatal(err)
	}
	defer created.clear()
	if _, err := prepareEntitySeed(EntitySecurityInput{RecoveryPhrase: created.phrase}); err == nil {
		t.Fatal("expected protected recovery phrase to require its passphrase")
	}
	restored, err := prepareEntitySeed(EntitySecurityInput{RecoveryPhrase: created.phrase, RecoveryPassphrase: "separate recovery passphrase"})
	if err != nil {
		t.Fatal(err)
	}
	defer restored.clear()
	if restored.entityID != created.entityID {
		t.Fatal("recovery passphrase must restore the deterministic Entity")
	}
}

func TestEntityPeerAuthorityRejectsTampering(t *testing.T) {
	material, err := prepareEntitySeed(EntitySecurityInput{})
	if err != nil {
		t.Fatal(err)
	}
	defer material.clear()
	store, _ := newRoutingTestStore(t)
	peer, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	binding, err := signEntityPeerAuthority(material, peer, PeerRoleMain, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	binding.PeerID = "another-peer"
	if err := verifyEntityPeerAuthority(binding, material.entityPublicKey); err == nil {
		t.Fatal("tampering with a seed-issued peer binding must invalidate it")
	}
}

func TestComputerRegistrationRejectsTamperedEntityPeerAuthority(t *testing.T) {
	store, control := newRoutingTestStore(t)
	setup, err := control.EstablishProfile(ProfileSetupInput{})
	if err != nil {
		t.Fatal(err)
	}
	binding := *setup.RecoveryDescriptor.Coordinator
	binding.PublicKey = "tampered-public-key"
	if _, err := control.db.Exec(`UPDATE entity_seeds SET coordinator_binding=? WHERE entity_id=?`, jsonText(&binding), setup.Entity.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PublishLocalRuntimeInventory(nil); err == nil || !strings.Contains(err.Error(), "coordinator authority binding") {
		t.Fatalf("expected tampered authority binding to block trusted Computer registration, got %v", err)
	}
	localPeer, _ := store.LocalIdentity()
	if _, exists := store.GetNode(localPeer.NodeID); exists {
		t.Fatal("a peer with a tampered Entity authority binding must not become trusted")
	}
}
