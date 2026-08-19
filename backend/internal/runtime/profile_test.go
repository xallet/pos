package runtime

import "testing"

func TestEstablishProfileCreatesEntityAndManagingIdentity(t *testing.T) {
	store, control := newRoutingTestStore(t)
	_ = store
	setup, err := control.EstablishProfile(ProfileSetupInput{
		Profile:  ProfileInput{DisplayName: "Ada"},
		Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada's passkey"},
		Security: EntitySecurityInput{Passphrase: "correct horse battery staple"},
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
	if !setup.Security.PassphraseConfigured || setup.RecoveryBundle == nil || setup.RecoveryBundle.Cipher.Ciphertext == "" {
		t.Fatalf("expected encrypted Entity recovery material: %#v", setup)
	}
	exported, err := control.ExportEntityRecoveryBundle("correct horse battery staple")
	if err != nil || exported.Cipher.Ciphertext == "" || exported.EntityID != setup.Entity.ID {
		t.Fatalf("export Entity recovery bundle: %#v, %v", exported, err)
	}
	if _, err := control.ExportEntityRecoveryBundle("not the passphrase"); err == nil {
		t.Fatal("expected incorrect Entity passphrase to be rejected")
	}
	loaded, err := control.ProfileSetup()
	if err != nil || loaded.Profile.ID != setup.Profile.ID || loaded.Identity.ID != setup.Identity.ID {
		t.Fatalf("profile setup did not persist: %#v, %v", loaded, err)
	}
}

func TestEntityRecoveryBundleRestoresAnEmptyControlPlane(t *testing.T) {
	_, source := newRoutingTestStore(t)
	setup, err := source.EstablishProfile(ProfileSetupInput{
		Profile:  ProfileInput{DisplayName: "Ada"},
		Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada's first passkey"},
		Security: EntitySecurityInput{Passphrase: "correct horse battery staple"},
	})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := source.ExportEntityRecoveryBundle("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	_, recovered := newRoutingTestStore(t)
	result, err := recovered.ImportEntityRecoveryBundle(bundle, "correct horse battery staple", "Ada's new passkey")
	if err != nil {
		t.Fatal(err)
	}
	if result.Entity.ID != setup.Entity.ID || result.Profile.DisplayName != "Ada" || result.Identity.Label != "Ada's new passkey" || result.Identity.ID == setup.Identity.ID {
		t.Fatalf("unexpected recovered Entity setup: %#v", result)
	}
	if _, err := recovered.ImportEntityRecoveryBundle(bundle, "correct horse battery staple", "Another owner"); err == nil {
		t.Fatal("recovery import must not replace an established Entity")
	}
}
