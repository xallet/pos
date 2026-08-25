package protocol

import "testing"

func TestValidateSecretReferencesRejectsDuplicateNames(t *testing.T) {
	err := ValidateSecretReferences([]SecretReference{
		{Name: "TOKEN", Capability: "action"},
		{Name: "TOKEN", Capability: "observation"},
	})
	if err == nil {
		t.Fatal("expected duplicate secret names to be rejected")
	}
}

func TestValidateSecretReferenceContainsNoSecretValue(t *testing.T) {
	reference := SecretReference{Name: "TOKEN", Capability: "action"}
	if err := reference.Validate(); err != nil {
		t.Fatal(err)
	}
}
