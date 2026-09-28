package extension

import (
	"encoding/json"
	"testing"
)

func descriptor() Descriptor {
	return Descriptor{Protocol: Version, ID: "example-interface", Version: "1.0.0", Modes: []Mode{ModeCompiledIn, ModeProcessIPC}, Contributions: []Contribution{{ID: "http", Point: PointAPIInterface, ContractVersion: Version, HostOperations: []string{"http.facade"}}}}
}

func TestDescriptorAndSelectionAreStrict(t *testing.T) {
	d := descriptor()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (Selection{ImplementationID: d.ID, ContributionID: "http", ContractVersion: Version, Mode: ModeProcessIPC, Config: json.RawMessage(`{}`)}).ValidateAgainst(d); err != nil {
		t.Fatal(err)
	}
	for _, selection := range []Selection{{ImplementationID: d.ID, ContributionID: "http", ContractVersion: Version, Mode: ModeNativeLibrary}, {ImplementationID: d.ID, ContributionID: "missing", ContractVersion: Version, Mode: ModeProcessIPC}, {ImplementationID: d.ID, ContributionID: "http", ContractVersion: Version, Mode: ModeProcessIPC, Config: json.RawMessage(`{`)}, {ImplementationID: d.ID, ContributionID: "http", Mode: ModeProcessIPC}} {
		if err := selection.ValidateAgainst(d); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
}

func TestInvocationIsHostBoundAndBounded(t *testing.T) {
	valid := Invocation{Protocol: Version, InstanceID: "instance", Generation: 1, ContributionID: "http", RequestID: "request", Operation: "http.handle", Payload: json.RawMessage(`{}`)}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	valid.Generation = 0
	if err := valid.Validate(); err == nil {
		t.Fatal("unfenced invocation accepted")
	}
}

func TestExclusiveHostOperationsMustBeDeclaredOnce(t *testing.T) {
	d := descriptor()
	d.Contributions[0].ExclusiveHostOperations = []string{"http.facade"}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Contributions[0].ExclusiveHostOperations = []string{"missing"}
	if err := d.Validate(); err == nil {
		t.Fatal("undeclared exclusive host operation was accepted")
	}
}
