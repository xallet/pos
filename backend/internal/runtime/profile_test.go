package runtime

import (
	"strings"
	"testing"
)

func TestEstablishProfileCreatesDeterministicEntitySeed(t *testing.T) {
	store, control := newRoutingTestStore(t)
	_ = store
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
	descriptor, err := control.EntityRecoveryDescriptor()
	if err != nil || descriptor.EntityID != setup.Entity.ID || descriptor.EntityPublicKey == "" {
		t.Fatalf("export recovery descriptor: %#v, %v", descriptor, err)
	}
	loaded, err := control.ProfileSetup()
	if err != nil || loaded.Profile.ID != setup.Profile.ID || loaded.Identity.ID != setup.Identity.ID {
		t.Fatalf("profile setup did not persist: %#v, %v", loaded, err)
	}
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
	_, source := newRoutingTestStore(t)
	setup, err := source.EstablishProfile(ProfileSetupInput{
		Profile:  ProfileInput{DisplayName: "Ada"},
		Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada's first passkey"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, recovered := newRoutingTestStore(t)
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
	if _, err := prepareEntitySeed(EntitySecurityInput{RecoveryPhrase: created.phrase}); err == nil {
		t.Fatal("expected protected recovery phrase to require its passphrase")
	}
	restored, err := prepareEntitySeed(EntitySecurityInput{RecoveryPhrase: created.phrase, RecoveryPassphrase: "separate recovery passphrase"})
	if err != nil {
		t.Fatal(err)
	}
	if restored.entityID != created.entityID {
		t.Fatal("recovery passphrase must restore the deterministic Entity")
	}
}
