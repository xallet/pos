package kernel

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/akive/xallet/backend/protocol"
)

func TestStateBrokerScopesPackageStateAndSupportsVersions(t *testing.T) {
	store := NewMemoryStateStore()
	broker, err := NewStateBroker("package:worker/site", store)
	if err != nil {
		t.Fatal(err)
	}
	put := protocol.StateRequest{
		Protocol: protocol.StateProtocolVersion, RequestID: "put-1", Operation: protocol.StatePut,
		PackageID: "package:worker/site", Namespace: "checkpoint", Key: "cursor", Value: json.RawMessage(`4`),
	}
	response := broker.HandleState(context.Background(), put)
	if !response.OK || response.Value == nil || response.Value.Version != 1 {
		t.Fatalf("unexpected put response: %+v", response)
	}
	version := response.Value.Version
	get := put
	get.RequestID, get.Operation, get.Value = "get-1", protocol.StateGet, nil
	getResponse := broker.HandleState(context.Background(), get)
	if !getResponse.OK || string(getResponse.Value.Value) != "4" {
		t.Fatalf("unexpected get response: %+v", getResponse)
	}
	wrong := put
	wrong.RequestID, wrong.ExpectedVersion = "put-wrong", pointer(uint64(0))
	if response := broker.HandleState(context.Background(), wrong); response.OK || response.Error == nil || response.Error.Code != "state.conflict" {
		t.Fatalf("expected version conflict, got %+v", response)
	}
	otherPackage := put
	otherPackage.RequestID, otherPackage.PackageID = "put-other", "package:worker/other"
	if response := broker.HandleState(context.Background(), otherPackage); response.OK || response.Error == nil || response.Error.Code != "state.forbidden" {
		t.Fatalf("expected Package isolation, got %+v", response)
	}
	delete := put
	delete.RequestID, delete.Operation, delete.Value, delete.ExpectedVersion = "delete-1", protocol.StateDelete, nil, &version
	if response := broker.HandleState(context.Background(), delete); !response.OK {
		t.Fatalf("expected delete to succeed, got %+v", response)
	}
}

func TestMemoryStateStoreRequiresExpectedVersionForCreateOrUpdateWhenProvided(t *testing.T) {
	store := NewMemoryStateStore()
	request := protocol.StateRequest{
		Protocol: protocol.StateProtocolVersion, RequestID: "put-1", Operation: protocol.StatePut,
		PackageID: "package:worker/site", Namespace: "checkpoint", Key: "cursor", Value: json.RawMessage(`1`), ExpectedVersion: pointer(uint64(1)),
	}
	response := store.HandleState(context.Background(), request)
	if response.OK || response.Error == nil || response.Error.Code != "state.conflict" {
		t.Fatalf("expected create conflict for non-zero version, got %+v", response)
	}
}

func TestStateBrokerAdaptsToPackageTransportEnvelope(t *testing.T) {
	store := NewMemoryStateStore()
	broker, err := NewStateBroker("package:worker/site", store)
	if err != nil {
		t.Fatal(err)
	}
	state := protocol.StateRequest{
		Protocol: protocol.StateProtocolVersion, RequestID: "state-wire-1", Operation: protocol.StatePut,
		PackageID: "package:worker/site", Namespace: "checkpoint", Key: "cursor", Value: json.RawMessage(`7`),
	}
	request, err := protocol.NewStatePackageRequest(state)
	if err != nil {
		t.Fatal(err)
	}
	response := broker.HandlePackageRequest(context.Background(), request)
	decoded, err := protocol.StateResponseFromPackage(request, response)
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.OK || decoded.Value == nil || decoded.Value.Version != 1 {
		t.Fatalf("unexpected state Package response: %+v", decoded)
	}
}

func pointer(value uint64) *uint64 { return &value }
