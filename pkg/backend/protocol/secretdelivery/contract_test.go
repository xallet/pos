package secretdelivery

import "testing"

func TestReferenceDoesNotContainSecretValue(t *testing.T) {
	reference := Reference{EnvironmentKey: "API_TOKEN", Handle: "opaque-handle"}
	if err := reference.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateReferencesRejectsDuplicateEnvironmentKey(t *testing.T) {
	err := ValidateReferences([]Reference{
		{EnvironmentKey: "API_TOKEN", Handle: "first"},
		{EnvironmentKey: "API_TOKEN", Handle: "second"},
	})
	if err == nil {
		t.Fatal("expected duplicate environment key rejection")
	}
}

func TestResponseRejectsValueOnFailure(t *testing.T) {
	request := NewRequest("request", "xallet.io/package", "session", "handle")
	response := ErrorResponse(request, "unavailable")
	response.Value = "must-not-be-present"
	if err := response.Validate(request); err == nil {
		t.Fatal("expected failure response with value to be rejected")
	}
}
