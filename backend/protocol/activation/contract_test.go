package activation

import (
	"testing"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

func TestPlanBindsProviderNeutralProcessIntent(t *testing.T) {
	request := Request{Protocol: Version, RequestID: "activate-1", Operation: OperationPlan, Capability: "runtime.oci", RuntimeID: "docker"}
	response := Response{
		Protocol: Version, RequestID: request.RequestID,
		Observation: Observation{ProviderID: "xallet.io/example-runtime", RuntimeID: "docker", Status: StatusInstalled, Installed: true},
		Plan:        &Plan{ProviderID: "xallet.io/example-runtime", RuntimeID: "docker", Capability: "runtime.oci", Process: hostprotocol.ProcessIntent{Command: "example", Args: []string{"start"}}},
	}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := response.Validate(request); err != nil {
		t.Fatal(err)
	}
}

func TestReadyObservationCannotHideMissingInstallation(t *testing.T) {
	observation := Observation{ProviderID: "xallet.io/example-runtime", Status: StatusReady, Ready: true}
	if err := observation.Validate(); err == nil {
		t.Fatal("expected invalid ready observation")
	}
}
