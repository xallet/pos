package oci

import (
	"encoding/json"
	"strings"
	"testing"

	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

func TestRequestCarriesOpaqueSecretDeliveryReferenceOnly(t *testing.T) {
	request := NewRequest("create", "docker", OperationCreate)
	request.Instance = &InstanceSpec{
		Name: "worker", Image: "example/worker:1", SecretEnvironmentKeys: []string{"API_TOKEN"},
	}
	request.SecretDeliveries = []secretdelivery.Reference{{EnvironmentKey: "API_TOKEN", Handle: "opaque-handle"}}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "secret-value") {
		t.Fatal("OCI request leaked a secret value")
	}
}

func TestRequestRejectsUndeclaredSecretDeliveryKey(t *testing.T) {
	request := NewRequest("create", "docker", OperationCreate)
	request.Instance = &InstanceSpec{Name: "worker", Image: "example/worker:1", SecretEnvironmentKeys: []string{"API_TOKEN"}}
	request.SecretDeliveries = []secretdelivery.Reference{{EnvironmentKey: "OTHER_TOKEN", Handle: "opaque-handle"}}
	if err := request.Validate(); err == nil {
		t.Fatal("expected undeclared secret delivery key to be rejected")
	}
}
