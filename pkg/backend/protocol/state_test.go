package protocol

import (
	"encoding/json"
	"testing"
)

func TestValidateStateRequestAcceptsNamespacedPut(t *testing.T) {
	request := StateRequest{
		Protocol: StateProtocolVersion, RequestID: "state-1", Operation: StatePut,
		PackageID: "package:worker/site", Namespace: "checkpoint", Key: "cursor",
		Value: json.RawMessage(`{"cursor":4}`),
	}
	if err := ValidateStateRequest(request); err != nil {
		t.Fatal(err)
	}
}

func TestValidateStateRequestRejectsUnsafeNamespace(t *testing.T) {
	request := StateRequest{
		Protocol: StateProtocolVersion, RequestID: "state-1", Operation: StateGet,
		PackageID: "package:worker/site", Namespace: "../secrets", Key: "token",
	}
	if err := ValidateStateRequest(request); err == nil {
		t.Fatal("expected unsafe state namespace to be rejected")
	}
}

func TestValidateStateRequestRejectsNonJSONValue(t *testing.T) {
	request := StateRequest{
		Protocol: StateProtocolVersion, RequestID: "state-1", Operation: StatePut,
		PackageID: "package:worker/site", Namespace: "checkpoint", Key: "cursor",
		Value: json.RawMessage(`not-json`),
	}
	if err := ValidateStateRequest(request); err == nil {
		t.Fatal("expected non-JSON state value to be rejected")
	}
}

func TestStateRequestUsesTheNormalPackageTransportEnvelope(t *testing.T) {
	state := StateRequest{
		Protocol: StateProtocolVersion, RequestID: "state-transport-1", Operation: StateGet,
		PackageID: "package:worker/site", Namespace: "checkpoint", Key: "cursor",
	}
	request, err := NewStatePackageRequest(state)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := StateRequestFromPackage(request)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.PackageID != state.PackageID || request.Operation != OperationStateGet {
		t.Fatalf("unexpected state Package envelope: request=%+v state=%+v", request, decoded)
	}
}
