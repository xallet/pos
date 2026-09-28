package pluginprotocol

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	packageprotocol "github.com/xallet/xallet/protocol"
)

func TestDecodeConfigRequiresAStrictObject(t *testing.T) {
	type config struct {
		Manager string `json:"manager"`
	}
	var decoded config
	if err := DecodeConfig([]byte(`{"manager":"npm"}`), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Manager != "npm" {
		t.Fatalf("config manager = %q", decoded.Manager)
	}
	for _, payload := range []string{
		`{"manager":"npm","managr":"typo"}`,
		`["npm"]`,
		`{"manager":"npm"} {"manager":"pip"}`,
	} {
		if err := DecodeConfig([]byte(payload), &decoded); err == nil {
			t.Fatalf("expected config %q to be rejected", payload)
		}
	}
	if err := DecodeConfig([]byte("null"), &decoded); err != nil {
		t.Fatalf("null config should use driver defaults: %v", err)
	}
}

func TestValidateConfigOnlyOwnsTheObjectEnvelope(t *testing.T) {
	if err := ValidateConfig([]byte(`{"futureDriverField":true}`)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfig([]byte(`true`)); err == nil {
		t.Fatal("expected a non-object config to be rejected")
	}
	if ConfigPresent(nil) || ConfigPresent([]byte(" null ")) || !ConfigPresent([]byte(" ")) || !ConfigPresent([]byte(`{}`)) {
		t.Fatal("unexpected config presence result")
	}
	if err := ValidateConfig([]byte(" ")); err == nil {
		t.Fatal("expected whitespace-only config to be rejected")
	}
}

func TestServeRoundTripsPluginHandshake(t *testing.T) {
	input := `{"protocol":"xallet.plugin.v1","requestId":"handshake-1","operation":"handshake"}`
	var output bytes.Buffer
	err := Serve(strings.NewReader(input), &output, func(request Request) Response {
		return NewHandshakeResponse(request, Descriptor{ID: "cloudflare", Version: "0.1.0", Kinds: []Kind{KindVirtualizer}, Capabilities: []string{string(CapabilityApply)}})
	})
	if err != nil {
		t.Fatalf("serve plugin request: %v", err)
	}
	var response Response
	if err := json.NewDecoder(&output).Decode(&response); err != nil {
		t.Fatalf("decode plugin response: %v", err)
	}
	if !response.OK || response.Protocol != Version || response.Plugin == nil || response.Plugin.ID != "cloudflare" {
		t.Fatalf("unexpected response: %+v", response)
	}
}

func TestDescriptorCarriesPackageRelationships(t *testing.T) {
	descriptor := Descriptor{
		ID: "xallet.worker.site", Version: "1.0.0", Protocol: Version,
		Surfaces:      []Surface{SurfaceObservation, SurfaceAction},
		SecretRefs:    []packageprotocol.SecretReference{{Name: "WORKER_TOKEN", Capability: "action"}},
		Relationships: []packageprotocol.PackageRelationship{{Kind: packageprotocol.RelationshipUses, Target: "container:site"}},
	}
	payload, err := json.Marshal(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Descriptor
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Relationships) != 1 || decoded.Relationships[0].Target != "container:site" || len(decoded.Surfaces) != 2 || len(decoded.SecretRefs) != 1 {
		t.Fatalf("descriptor relationships were not preserved: %+v", decoded.Relationships)
	}
}

func TestPublicPluginContractCarriesScopedExecutionIdentity(t *testing.T) {
	request := Request{
		Protocol: Version, RequestID: "apply-1", Operation: OperationApply,
		Surface: SurfaceAction, Plugin: "xallet.worker.site", PackageID: "xallet.io/process-runner", TargetPackageID: "package:worker/site",
		NodeID: "node:local", WorkerID: "worker:site", BuilderPackageID: "package:builder/python", ContainerID: "container:site",
		ApprovalID: "approval:1", CapabilityContext: []string{"network.public"},
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, Decision: packageprotocol.AuthorizationApproved,
			Action: "apply", Capability: "worker.apply", PackageID: "xallet.io/process-runner",
			NodeID: "node:local", WorkerID: "worker:site", BuilderPackageID: "package:builder/python", ContainerID: "container:site", ApprovalID: "approval:1",
		},
	}
	if err := Validate(request); err != nil {
		t.Fatal(err)
	}
	if request.PackageID == "" || request.TargetPackageID == "" || request.NodeID == "" || request.WorkerID == "" || request.BuilderPackageID == "" || request.ContainerID == "" || request.ApprovalID == "" {
		t.Fatalf("scoped execution identity is incomplete: %+v", request)
	}
	if request.Authorization == nil || !request.Authorization.AllowsAction() {
		t.Fatalf("authorization context is missing or does not allow the action: %+v", request.Authorization)
	}
}

func TestPluginRequestRejectsMismatchedAuthorizationPackage(t *testing.T) {
	err := Validate(Request{
		Protocol: Version, RequestID: "apply-authorization", Operation: OperationApply, Plugin: "xallet.worker.site",
		PackageID: "package:worker/site", Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, Decision: packageprotocol.AuthorizationApproved,
			Action: "apply", Capability: "worker.apply", PackageID: "package:worker/other",
		},
	})
	if err == nil {
		t.Fatal("expected authorization Package mismatch to be rejected")
	}
}

func TestPublicPluginContractRejectsMissingRequestID(t *testing.T) {
	if err := Validate(Request{Protocol: Version, Operation: OperationHandshake}); err == nil {
		t.Fatal("expected a plugin request without an id to be rejected")
	}
}

func TestPluginRequestRejectsMismatchedSurface(t *testing.T) {
	err := Validate(Request{Protocol: Version, RequestID: "observe-1", Operation: OperationObserve, Surface: SurfaceAction, Plugin: "xallet.observer"})
	if err == nil {
		t.Fatal("expected observation to reject the action surface")
	}
}

func TestEventConsumerOperationUsesTheEventConsumerSurface(t *testing.T) {
	request := Request{Protocol: Version, RequestID: "event-consume-1", Operation: OperationEventConsume, Surface: SurfaceEventConsumer, Plugin: "xallet.worker.delivery"}
	if err := Validate(request); err != nil {
		t.Fatal(err)
	}
	response := NewResponse(request, Result{Status: "delivered", Payload: json.RawMessage(`{"accepted":true}`)})
	if err := ValidateResponse(request, response); err != nil {
		t.Fatal(err)
	}
	response = NewResponse(request, Result{Output: "provider-private-response"})
	if err := ValidateResponse(request, response); err == nil {
		t.Fatal("expected event-consumer raw provider output to be rejected")
	}
}

func TestDescriptorRejectsUnknownSurface(t *testing.T) {
	err := (Descriptor{ID: "xallet.test", Version: "0.1.0", Protocol: Version, Surfaces: []Surface{"unknown"}}).Validate()
	if err == nil {
		t.Fatal("expected an unknown plugin surface to be rejected")
	}
}

func TestPluginRequestRejectsUnsupportedVersion(t *testing.T) {
	err := Validate(Request{Protocol: "xallet.plugin.v0", RequestID: "version-1", Operation: OperationHandshake})
	if err == nil {
		t.Fatal("expected an unsupported plugin protocol version to be rejected")
	}
}

func TestPluginObservationResponseRejectsRawProviderOutput(t *testing.T) {
	request := Request{Protocol: Version, RequestID: "observe-raw", Operation: OperationObserve, Plugin: "xallet.observer"}
	response := NewResponse(request, Result{Status: "running", Output: "provider-private-payload"})
	if err := ValidateResponse(request, response); err == nil {
		t.Fatal("expected raw provider output to be rejected from an observation response")
	}
}

func TestOrganizerPlanResponseIsTypedAndValidated(t *testing.T) {
	request := Request{Protocol: Version, RequestID: "plan-1", Operation: OperationPlan, Plugin: "xallet.organizer"}
	response := NewResponse(request, Result{Plan: &Plan{
		ID: "plan:1", Status: "ready", RequiresApproval: true,
		Changes: []PlanChange{{ID: "resource:1", Action: "update", Resource: "workspace", Summary: "update workspace"}},
	}})
	if err := ValidateResponse(request, response); err != nil {
		t.Fatal(err)
	}
	response.Result.Plan.Changes[0].ID = ""
	if err := ValidateResponse(request, response); err == nil {
		t.Fatal("expected an invalid plan change to be rejected")
	}
}

func TestPluginCheckpointOperationsCarryBoundedWorkerState(t *testing.T) {
	checkpoint, err := packageprotocol.NewWorkerCheckpoint("worker:site", "package:worker/site", "1", json.RawMessage(`{"cursor":4}`))
	if err != nil {
		t.Fatal(err)
	}
	request := Request{
		Protocol: Version, RequestID: "checkpoint-import-1", Operation: OperationCheckpointImport,
		Surface: SurfaceAction, Plugin: "xallet.worker.site", PackageID: checkpoint.PackageID,
		NodeID: "node:target", WorkerID: checkpoint.WorkerID, Checkpoint: &checkpoint,
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, Decision: packageprotocol.AuthorizationApproved,
			Action: OperationCheckpointImport, Capability: "worker." + OperationCheckpointImport,
			PackageID: checkpoint.PackageID, NodeID: "node:target", WorkerID: checkpoint.WorkerID,
		},
	}
	if err := Validate(request); err != nil {
		t.Fatal(err)
	}
	response := NewResponse(Request{Protocol: Version, RequestID: "checkpoint-export-1", Operation: OperationCheckpointExport, Plugin: "xallet.worker.site", PackageID: checkpoint.PackageID, NodeID: "node:source", WorkerID: checkpoint.WorkerID}, Result{Checkpoint: &checkpoint})
	response.RequestID = "checkpoint-export-1"
	if err := ValidateResponse(Request{Protocol: Version, RequestID: "checkpoint-export-1", Operation: OperationCheckpointExport, Plugin: "xallet.worker.site", PackageID: checkpoint.PackageID, NodeID: "node:source", WorkerID: checkpoint.WorkerID}, response); err != nil {
		t.Fatal(err)
	}
}
