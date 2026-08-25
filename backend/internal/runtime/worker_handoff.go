package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/google/uuid"
)

const workerHandoffEndpointCapability = "runtime.worker.handoff"

type workerHandoffStartInput struct {
	TargetNodeID string                            `json:"targetNodeId"`
	Mode         packageprotocol.WorkerHandoffMode `json:"mode"`
	Stateful     bool                              `json:"stateful,omitempty"`
	GrantID      string                            `json:"grantId,omitempty"`
	ApprovalID   string                            `json:"approvalId,omitempty"`
}

// handleWorkerLoadHandoff starts the source-side two-phase handoff. The
// target is prepared first, the source is stopped second, and the target is
// activated only after the source confirms that stop completed.
func (s *Server) handleWorkerLoadHandoff(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input workerHandoffStartInput
	if !decodeBody(w, r, &input) {
		return
	}
	if input.Mode == "" {
		input.Mode = packageprotocol.WorkerHandoffRestart
	}
	if strings.TrimSpace(input.TargetNodeID) == "" {
		http.Error(w, "targetNodeId is required", http.StatusBadRequest)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	record, approval, authorized, err := s.dispatchWorkerHandoff(r.Context(), control, load, input)
	if err != nil {
		routingError(w, err)
		return
	}
	if !authorized {
		writeJSON(w, map[string]any{
			"status":   "requires_approval",
			"approval": approval,
		}, http.StatusAccepted)
		return
	}
	writeJSON(w, record, http.StatusAccepted)
}

func (s *Server) dispatchWorkerHandoff(
	ctx context.Context,
	control *ControlPlane,
	load Manifest,
	input workerHandoffStartInput,
) (packageprotocol.WorkerHandoffRecord, LoadApproval, bool, error) {
	driver, err := s.supervisor.driverFor(load)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, err
	}
	if driver.Kind != DriverProcess || strings.TrimSpace(driver.Package) == "" {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, errors.New("only Worker Packages can be handed off")
	}
	if input.Mode == packageprotocol.WorkerHandoffCheckpoint && !input.Stateful {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, errors.New("checkpoint Worker handoff must be stateful")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, err
	}
	if input.TargetNodeID == identity.NodeID {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, errors.New("Worker handoff target must be a different Node")
	}
	target, found := s.store.GetNode(input.TargetNodeID)
	if !found || target.EntityID == "" || !isRuntimePeer(target) ||
		(target.TrustLevel != NodeTrustPaired && target.TrustLevel != NodeTrustTrusted) {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, ErrNodeNotTrusted
	}
	entity, err := control.GetEntity()
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, err
	}
	if target.EntityID != entity.ID {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, ErrNodeNotTrusted
	}
	pocketID, item, scoped := s.store.loadPocketItemContext(load.ID)
	if !scoped || pocketID == "" || item.ID == "" {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, errors.New("Worker handoff requires a Pocket-scoped Worker Item")
	}
	state, found := s.store.Get(load.ID)
	if !found || (state.Status != StatusRunning && state.Status != StatusStarting) {
		return packageprotocol.WorkerHandoffRecord{}, LoadApproval{}, false, errors.New("Worker must be running before handoff")
	}
	revision := 1
	if current, placementErr := control.GetLoadPlacement(load.ID); placementErr == nil && current.Revision > 0 {
		revision = current.Revision + 1
	}
	placement := LoadPlacement{
		LoadID: load.ID, PocketID: pocketID, ServiceID: load.ServiceID, EntityID: entity.ID,
		TargetNodeID: input.TargetNodeID, Revision: revision, Status: LoadPlacementPlanned,
		Reason:    "Worker handoff target",
		CreatedAt: control.now(), UpdatedAt: control.now(),
	}
	approval, authorized, err := control.AuthorizeLoadAction(load, placement, "handoff", input.GrantID, input.ApprovalID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	if !authorized {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, nil
	}
	if approval.ID == "" || approval.Status != LoadApprovalApproved {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, errors.New("approved Worker handoff authorization is unavailable")
	}
	intentRecord, found := s.store.GetPocketRecord(pocketID)
	if !found {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, errors.New("Worker Pocket intent is unavailable")
	}
	idempotencyKey := workerHandoffIdempotencyKey(load.ID, input.TargetNodeID, input.Mode, input.Stateful, approval.ID)
	if existing, lookupErr := control.GetWorkerHandoffByIdempotency(idempotencyKey); lookupErr == nil {
		return existing, approval, true, nil
	} else if !errors.Is(lookupErr, sql.ErrNoRows) && !errors.Is(lookupErr, ErrWorkerHandoffNotFound) {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, lookupErr
	}
	handoffID := routingID("handoff")
	request := packageprotocol.WorkerHandoffRequest{
		Protocol: packageprotocol.WorkerHandoffProtocolVersion, RequestID: handoffID,
		IdempotencyKey: idempotencyKey, SourceLoadID: load.ID,
		WorkerID: s.store.WorkerIDForLoad(load.ID), PackageID: driver.Package,
		SourceNodeID: identity.NodeID, TargetNodeID: input.TargetNodeID,
		PocketID: pocketID, ItemID: item.ID, Mode: input.Mode, DesiredStatus: "running",
		Stateful: input.Stateful, CapabilityContext: append([]string(nil), load.Capabilities...),
	}
	authorizationRequest := packageprotocol.AuthorizationRequest{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: handoffID,
		Action: "handoff", Capability: "worker.handoff", PackageID: driver.Package,
		NodeID: identity.NodeID, TargetNodeID: input.TargetNodeID, WorkerID: request.WorkerID,
		PocketID: pocketID, ItemID: item.ID, GrantID: approval.GrantID, ApprovalID: approval.ID,
		CapabilityContext: append([]string(nil), load.Capabilities...),
	}
	authorization, err := packagekernel.BuildAuthorizationContext(authorizationRequest, packageprotocol.AuthorizationDecisionRecord{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: handoffID,
		Decision: packageprotocol.AuthorizationApproved, GrantID: approval.GrantID, ApprovalID: approval.ID,
		Reason: "approved Worker handoff",
	})
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	request.Authorization = &authorization
	var checkpoint *packageprotocol.WorkerCheckpoint
	if request.Mode == packageprotocol.WorkerHandoffCheckpoint {
		checkpointAuthorization, checkpointErr := workerHandoffCheckpointAuthorization(request, identity.NodeID, pluginprotocol.OperationCheckpointExport)
		if checkpointErr != nil {
			return packageprotocol.WorkerHandoffRecord{}, approval, false, checkpointErr
		}
		checkpoint, err = s.supervisor.exportWorkerCheckpoint(ctx, load, driver, &checkpointAuthorization)
		if err != nil {
			return packageprotocol.WorkerHandoffRecord{}, approval, false, err
		}
	}
	record := packageprotocol.WorkerHandoffRecord{
		ID: handoffID, Protocol: packageprotocol.WorkerHandoffProtocolVersion,
		RequestID: handoffID, IdempotencyKey: idempotencyKey, WorkerID: request.WorkerID,
		PackageID: request.PackageID, SourceNodeID: request.SourceNodeID, TargetNodeID: request.TargetNodeID,
		PocketID: pocketID, ItemID: item.ID, ApprovalID: approval.ID, Mode: input.Mode,
		Stage: packageprotocol.WorkerHandoffRequested, CreatedAt: control.now(), UpdatedAt: control.now(),
		Checkpoint: checkpoint,
	}
	if err := control.SaveWorkerHandoff(record); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	control.audit(entity.ID, "WORKER_HANDOFF_REQUESTED", handoffID, map[string]any{
		"workerId": request.WorkerID, "sourceNodeId": request.SourceNodeID, "targetNodeId": request.TargetNodeID,
		"packageId": request.PackageID, "mode": request.Mode,
	})
	endpoint, err := workerHandoffEndpoint(control, input.TargetNodeID)
	if err != nil {
		_, _ = control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffRequested, err.Error(), true)
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	command := WorkerHandoffCommandInput{
		HandoffID: handoffID, SourceLoadID: load.ID, Request: request,
		PocketScoped: true, PocketIntent: pointerPocketIntent(intentRecord), Approval: &approval,
		Checkpoint: checkpoint,
	}
	command.Signature, err = signWorkerHandoffCommand(command, identity)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	prepared, err := postWorkerHandoffCommand(ctx, control, endpoint, command)
	if err != nil {
		_, _ = control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffRequested, err.Error(), true)
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	if prepared.ID != handoffID || prepared.Stage != packageprotocol.WorkerHandoffPrepared {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, errors.New("target did not prepare the Worker handoff")
	}
	if _, err := control.SetWorkerHandoffTargetLoad(handoffID, prepared.TargetLoadID); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	if _, err := control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffPrepared, "target Worker Load prepared", false); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	if _, err := s.supervisor.Stop(ctx, load); err != nil {
		_, _ = control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffPrepared, "source Worker could not stop: "+err.Error(), true)
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	if _, err := control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffSourceStopped, "source Worker stopped", false); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	activation := WorkerHandoffActivationInput{HandoffID: handoffID, SourceNodeID: identity.NodeID}
	activation.Signature, err = signWorkerHandoffActivation(activation, identity)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	committed, err := postWorkerHandoffActivation(ctx, control, endpoint, activation)
	if err != nil {
		// The source is already stopped. Keep the record at source-stopped so
		// an operator can safely resume activation without starting a second
		// source Worker or cancelling both sides.
		_, _ = control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffSourceStopped, "target activation pending: "+err.Error(), true)
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	if committed.Stage != packageprotocol.WorkerHandoffCommitted {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, errors.New("target did not commit the Worker handoff")
	}
	if _, err := control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffTargetStarted, "target Worker started", false); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, approval, false, err
	}
	final, err := control.UpdateWorkerHandoffStage(handoffID, packageprotocol.WorkerHandoffCommitted, "Worker handoff committed", false)
	return final, approval, true, err
}

func pointerPocketIntent(record PocketRecord) *PocketIntent {
	intent := pocketIntentFromRecord(record)
	return &intent
}

func (s *Server) cancelWorkerHandoff(ctx context.Context, control *ControlPlane, record packageprotocol.WorkerHandoffRecord) (packageprotocol.WorkerHandoffRecord, error) {
	if record.Stage == packageprotocol.WorkerHandoffRequested {
		cancelled, err := control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffCancelled, "Worker handoff cancelled before target preparation", false)
		if err == nil {
			if entity, entityErr := control.GetEntity(); entityErr == nil {
				control.audit(entity.ID, "WORKER_HANDOFF_CANCELLED", record.ID, map[string]any{"workerId": record.WorkerID})
			}
		}
		return cancelled, err
	}
	if record.Stage != packageprotocol.WorkerHandoffPrepared {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("Worker handoff can only be cancelled while requested or prepared")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if record.SourceNodeID != identity.NodeID {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("only the source Node can cancel this Worker handoff")
	}
	endpoint, err := workerHandoffEndpoint(control, record.TargetNodeID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	cancel := WorkerHandoffCancelInput{HandoffID: record.ID, SourceNodeID: identity.NodeID}
	cancel.Signature, err = signWorkerHandoffCancel(cancel, identity)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	target, err := postWorkerHandoffCancel(ctx, control, endpoint, cancel)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if target.Stage != packageprotocol.WorkerHandoffCancelled {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("target did not cancel the Worker handoff")
	}
	cancelled, err := control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffCancelled, "target Worker handoff cancelled", false)
	if err == nil {
		if entity, entityErr := control.GetEntity(); entityErr == nil {
			control.audit(entity.ID, "WORKER_HANDOFF_CANCELLED", record.ID, map[string]any{"workerId": record.WorkerID, "targetNodeId": record.TargetNodeID})
		}
	}
	return cancelled, err
}

func (s *Server) resumeWorkerHandoff(ctx context.Context, control *ControlPlane, record packageprotocol.WorkerHandoffRecord) (packageprotocol.WorkerHandoffRecord, error) {
	if record.Stage != packageprotocol.WorkerHandoffSourceStopped {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("only a source-stopped Worker handoff can be resumed")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if record.SourceNodeID != identity.NodeID {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("only the source Node can resume this Worker handoff")
	}
	endpoint, err := workerHandoffEndpoint(control, record.TargetNodeID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	activation := WorkerHandoffActivationInput{HandoffID: record.ID, SourceNodeID: identity.NodeID}
	activation.Signature, err = signWorkerHandoffActivation(activation, identity)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	target, err := postWorkerHandoffActivation(ctx, control, endpoint, activation)
	if err != nil {
		_, _ = control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffSourceStopped, "target activation pending: "+err.Error(), true)
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if target.Stage != packageprotocol.WorkerHandoffCommitted {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("target did not commit the resumed Worker handoff")
	}
	if _, err := control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffTargetStarted, "target Worker started", false); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffCommitted, "Worker handoff resumed and committed", false)
}

func workerHandoffIdempotencyKey(loadID, targetNodeID string, mode packageprotocol.WorkerHandoffMode, stateful bool, approvalID string) string {
	return "worker-handoff:" + loadID + ":" + targetNodeID + ":" + string(mode) + ":" + fmt.Sprint(stateful) + ":" + approvalID
}

func workerHandoffCheckpointAuthorization(request packageprotocol.WorkerHandoffRequest, nodeID, operation string) (packageprotocol.AuthorizationContext, error) {
	if request.Authorization == nil || !request.Authorization.AllowsAction() {
		return packageprotocol.AuthorizationContext{}, errors.New("approved Worker handoff authorization is required for checkpoint transfer")
	}
	authorizationRequest := packageprotocol.AuthorizationRequest{
		Protocol:  packageprotocol.AuthorizationProtocolVersion,
		RequestID: request.RequestID + ":" + operation,
		Action:    operation, Capability: "worker." + operation,
		PackageID: request.PackageID, NodeID: nodeID, TargetNodeID: request.TargetNodeID,
		WorkerID: request.WorkerID, PocketID: request.PocketID, ItemID: request.ItemID,
		GrantID: request.Authorization.GrantID, ApprovalID: request.Authorization.ApprovalID,
		CapabilityContext: append([]string(nil), request.CapabilityContext...),
	}
	return packagekernel.BuildAuthorizationContext(authorizationRequest, packageprotocol.AuthorizationDecisionRecord{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: authorizationRequest.RequestID,
		Decision: packageprotocol.AuthorizationApproved, GrantID: authorizationRequest.GrantID,
		ApprovalID: authorizationRequest.ApprovalID, Reason: "approved Worker checkpoint transfer",
	})
}

func workerHandoffRecordCheckpointAuthorization(record packageprotocol.WorkerHandoffRecord, nodeID, operation string) (packageprotocol.AuthorizationContext, error) {
	authorizationRequest := packageprotocol.AuthorizationRequest{
		Protocol:  packageprotocol.AuthorizationProtocolVersion,
		RequestID: record.ID + ":" + operation,
		Action:    operation, Capability: "worker." + operation,
		PackageID: record.PackageID, NodeID: nodeID, TargetNodeID: record.TargetNodeID,
		WorkerID: record.WorkerID, PocketID: record.PocketID, ItemID: record.ItemID,
		ApprovalID: record.ApprovalID,
	}
	return packagekernel.BuildAuthorizationContext(authorizationRequest, packageprotocol.AuthorizationDecisionRecord{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: authorizationRequest.RequestID,
		Decision: packageprotocol.AuthorizationApproved, ApprovalID: record.ApprovalID,
		Reason: "approved Worker checkpoint import",
	})
}

func workerHandoffEndpoint(control *ControlPlane, targetNodeID string) (string, error) {
	endpoints, err := control.ListEndpoints(targetNodeID)
	if err != nil {
		return "", err
	}
	for _, endpoint := range endpoints {
		if endpoint.Enabled && endpoint.Capability == workerHandoffEndpointCapability && strings.TrimSpace(endpoint.URL) != "" {
			return endpoint.URL, nil
		}
	}
	return "", errors.New("target host has no enabled runtime.worker.handoff endpoint")
}

func postWorkerHandoffCommand(ctx context.Context, control *ControlPlane, endpoint string, input WorkerHandoffCommandInput) (packageprotocol.WorkerHandoffRecord, error) {
	payload, err := json.Marshal(input)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return packageprotocol.WorkerHandoffRecord{}, errors.New(strings.TrimSpace(string(body)))
	}
	var record packageprotocol.WorkerHandoffRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return record, record.Validate()
}

func postWorkerHandoffActivation(ctx context.Context, control *ControlPlane, endpoint string, input WorkerHandoffActivationInput) (packageprotocol.WorkerHandoffRecord, error) {
	activationURL, err := workerHandoffActivationURL(endpoint, input.HandoffID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, activationURL, bytes.NewReader(payload))
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return packageprotocol.WorkerHandoffRecord{}, errors.New(strings.TrimSpace(string(body)))
	}
	var record packageprotocol.WorkerHandoffRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return record, record.Validate()
}

func postWorkerHandoffCancel(ctx context.Context, control *ControlPlane, endpoint string, input WorkerHandoffCancelInput) (packageprotocol.WorkerHandoffRecord, error) {
	cancelURL, err := workerHandoffCancelURL(endpoint, input.HandoffID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, cancelURL, bytes.NewReader(payload))
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return packageprotocol.WorkerHandoffRecord{}, errors.New(strings.TrimSpace(string(body)))
	}
	var record packageprotocol.WorkerHandoffRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	return record, record.Validate()
}

func workerHandoffActivationURL(endpoint, handoffID string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("worker handoff endpoint is not a valid URL")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/" + url.PathEscape(handoffID) + "/activate"
	return parsed.String(), nil
}

func workerHandoffCancelURL(endpoint, handoffID string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("worker handoff endpoint is not a valid URL")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/" + url.PathEscape(handoffID) + "/cancel"
	return parsed.String(), nil
}

func signWorkerHandoffCommand(input WorkerHandoffCommandInput, identity LocalNodeIdentity) (string, error) {
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return "", errors.New("local node has no valid signing key")
	}
	payload, err := workerHandoffSigningPayload(input)
	if err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(privateKey), payload)), nil
}

func verifyWorkerHandoffCommandSignature(source NodeRecord, input WorkerHandoffCommandInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("Worker handoff source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), workerHandoffSigningPayloadBytes(input), signature) {
		return errors.New("invalid Worker handoff signature")
	}
	return nil
}

func workerHandoffSigningPayload(input WorkerHandoffCommandInput) ([]byte, error) {
	return workerHandoffSigningPayloadBytesWithError(input)
}

func workerHandoffSigningPayloadBytes(input WorkerHandoffCommandInput) []byte {
	payload, _ := workerHandoffSigningPayloadBytesWithError(input)
	return payload
}

func workerHandoffSigningPayloadBytesWithError(input WorkerHandoffCommandInput) ([]byte, error) {
	copy := input
	copy.Signature = ""
	body, err := json.Marshal(copy)
	if err != nil {
		return nil, err
	}
	return append([]byte("xallet-worker-handoff-v1\n"), body...), nil
}

func signWorkerHandoffActivation(input WorkerHandoffActivationInput, identity LocalNodeIdentity) (string, error) {
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return "", errors.New("local node has no valid signing key")
	}
	payload := workerHandoffActivationSigningPayload(input)
	return base64.RawStdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(privateKey), payload)), nil
}

func verifyWorkerHandoffActivationSignature(source NodeRecord, input WorkerHandoffActivationInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("Worker handoff source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), workerHandoffActivationSigningPayload(input), signature) {
		return errors.New("invalid Worker handoff activation signature")
	}
	return nil
}

func workerHandoffActivationSigningPayload(input WorkerHandoffActivationInput) []byte {
	return []byte("xallet-worker-handoff-activate-v1\n" + input.SourceNodeID + "\n" + input.HandoffID)
}

func signWorkerHandoffCancel(input WorkerHandoffCancelInput, identity LocalNodeIdentity) (string, error) {
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return "", errors.New("local node has no valid signing key")
	}
	payload := workerHandoffCancelSigningPayload(input)
	return base64.RawStdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(privateKey), payload)), nil
}

func verifyWorkerHandoffCancelSignature(source NodeRecord, input WorkerHandoffCancelInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("Worker handoff source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), workerHandoffCancelSigningPayload(input), signature) {
		return errors.New("invalid Worker handoff cancellation signature")
	}
	return nil
}

func workerHandoffCancelSigningPayload(input WorkerHandoffCancelInput) []byte {
	return []byte("xallet-worker-handoff-cancel-v1\n" + input.SourceNodeID + "\n" + input.HandoffID)
}

func (s *Server) handleRemoteWorkerHandoffCommand(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/api/worker-handoffs" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input WorkerHandoffCommandInput
	if !decodeBody(w, r, &input) {
		return
	}
	record, duplicate, err := s.acceptWorkerHandoffCommand(r.Context(), control, input)
	if err != nil {
		routingError(w, err)
		return
	}
	if duplicate {
		writeJSON(w, record, http.StatusOK)
		return
	}
	writeJSON(w, record, http.StatusAccepted)
}

func (s *Server) acceptWorkerHandoffCommand(
	ctx context.Context,
	control *ControlPlane,
	input WorkerHandoffCommandInput,
) (packageprotocol.WorkerHandoffRecord, bool, error) {
	if strings.TrimSpace(input.HandoffID) == "" || strings.TrimSpace(input.SourceLoadID) == "" || strings.TrimSpace(input.Signature) == "" {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("handoffId, sourceLoadId, and signature are required")
	}
	if _, err := uuid.Parse(input.SourceLoadID); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("sourceLoadId must be a UUID")
	}
	if input.Request.SourceLoadID != input.SourceLoadID || input.Request.RequestID != input.HandoffID {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("Worker handoff request identity does not match its envelope")
	}
	if err := input.Request.Validate(); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	if err := input.Request.ValidateAuthorization(); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	entity, err := control.GetEntity()
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	source, targetEntity, identity, err := s.validateRemoteLoadSource(control, input.Request.SourceNodeID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	if targetEntity.ID != entity.ID || input.Request.TargetNodeID != identity.NodeID {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("Worker handoff target Node does not match the receiving host")
	}
	if err := verifyWorkerHandoffCommandSignature(source, input); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	if existing, lookupErr := control.GetWorkerHandoffByIdempotency(input.Request.IdempotencyKey); lookupErr == nil {
		if !sameWorkerHandoffRequest(existing, input.Request) {
			return packageprotocol.WorkerHandoffRecord{}, false, errors.New("Worker handoff idempotency key was already used for another request")
		}
		return existing, true, nil
	} else if !errors.Is(lookupErr, sql.ErrNoRows) && !errors.Is(lookupErr, ErrWorkerHandoffNotFound) {
		return packageprotocol.WorkerHandoffRecord{}, false, lookupErr
	}
	if input.Request.Mode == packageprotocol.WorkerHandoffRestart && input.Checkpoint != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("restart Worker handoff must not carry a checkpoint")
	}
	if input.Request.Mode == packageprotocol.WorkerHandoffCheckpoint {
		if input.Checkpoint == nil {
			return packageprotocol.WorkerHandoffRecord{}, false, errors.New("checkpoint Worker handoff requires checkpoint data")
		}
		if err := input.Checkpoint.Validate(); err != nil {
			return packageprotocol.WorkerHandoffRecord{}, false, err
		}
		if input.Checkpoint.WorkerID != input.Request.WorkerID || input.Checkpoint.PackageID != input.Request.PackageID {
			return packageprotocol.WorkerHandoffRecord{}, false, errors.New("Worker checkpoint identity does not match handoff request")
		}
	}
	if !input.PocketScoped || input.PocketIntent == nil {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("Worker handoff requires a portable Pocket intent")
	}
	if err := s.admitRemoteWorkerPocketIntent(input.Request, *input.PocketIntent); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	load, found := s.workerHandoffTargetLoad(input.Request)
	if !found {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("target host could not materialize the Worker Load")
	}
	driver, err := s.supervisor.driverFor(load)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	if driver.Kind != DriverProcess || driver.Package != input.Request.PackageID {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("target Pocket does not provide the requested Worker Package")
	}
	if s.supervisor.plugins == nil {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("target Worker Package registry is unavailable")
	}
	worker, found := s.supervisor.resolveExecutionPlugin(driver.Package, "", driver.PluginVersion, PackageRoleWorker)
	if !found || worker == nil || !containsPluginKind(worker.Descriptor().Kinds, pluginprotocol.KindWorker) {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("target Worker Package is not installed")
	}
	plan, err := packagekernel.PlanWorkerHandoff(input.Request, packagekernel.WorkerHandoffCandidate{
		NodeID: identity.NodeID, PackageID: input.Request.PackageID, Trusted: true, Ready: true,
		PackageAvailable: true, SupportsCheckpoint: workerSupportsCheckpoint(worker.Descriptor()),
	}, s.supervisor.WorkerHandoffPolicy())
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	if plan.Decision != packagekernel.WorkerHandoffAllowed {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New(plan.Reason)
	}
	if input.Approval == nil || input.Approval.ID != input.Request.Authorization.ApprovalID ||
		input.Approval.Status != LoadApprovalApproved || input.Approval.TargetNodeID != identity.NodeID ||
		input.Approval.Action != "handoff" {
		return packageprotocol.WorkerHandoffRecord{}, false, errors.New("approved Worker handoff authorization is unavailable on the target host")
	}
	if err := control.applyLoadApproval(*input.Approval); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	record := packageprotocol.WorkerHandoffRecord{
		ID: input.HandoffID, Protocol: packageprotocol.WorkerHandoffProtocolVersion,
		RequestID: input.Request.RequestID, IdempotencyKey: input.Request.IdempotencyKey,
		WorkerID: input.Request.WorkerID, PackageID: input.Request.PackageID,
		SourceNodeID: input.Request.SourceNodeID, TargetNodeID: input.Request.TargetNodeID,
		PocketID: input.Request.PocketID, ItemID: input.Request.ItemID, ApprovalID: input.Request.Authorization.ApprovalID,
		Mode: input.Request.Mode, Stage: packageprotocol.WorkerHandoffPrepared, TargetLoadID: load.ID,
		Reason: "target Worker Load prepared", CreatedAt: control.now(), UpdatedAt: control.now(),
		Checkpoint: packageprotocol.CloneWorkerCheckpoint(input.Checkpoint),
	}
	if err := control.SaveWorkerHandoff(record); err != nil {
		if existing, lookupErr := control.GetWorkerHandoffByIdempotency(input.Request.IdempotencyKey); lookupErr == nil {
			return existing, true, nil
		}
		return packageprotocol.WorkerHandoffRecord{}, false, err
	}
	control.audit(entity.ID, "WORKER_HANDOFF_PREPARED", record.ID, map[string]any{
		"workerId": record.WorkerID, "sourceNodeId": record.SourceNodeID, "targetNodeId": record.TargetNodeID,
		"targetLoadId": record.TargetLoadID,
	})
	_ = ctx
	return record, false, nil
}

func (s *Server) admitRemoteWorkerPocketIntent(request packageprotocol.WorkerHandoffRequest, intent PocketIntent) error {
	if intent.PocketID != request.PocketID {
		return errors.New("Worker handoff Pocket intent does not match the request")
	}
	if _, err := s.store.ApplyReplicatedPocketIntent(intent); err != nil {
		return fmt.Errorf("materialize remote Worker Pocket intent: %w", err)
	}
	pocket, found := s.store.GetPocketRecord(request.PocketID)
	if !found {
		return errors.New("target Worker Pocket was not materialized")
	}
	for _, item := range pocket.Items {
		if item.ID == request.ItemID {
			if item.Kind != PocketItemWorker || len(item.LoadIDs) == 0 {
				return errors.New("target Pocket Item is not a materialized Worker")
			}
			return nil
		}
	}
	return errors.New("target Pocket does not contain the requested Worker Item")
}

func (s *Server) workerHandoffTargetLoad(request packageprotocol.WorkerHandoffRequest) (Manifest, bool) {
	pocket, found := s.store.GetPocketRecord(request.PocketID)
	if !found {
		return Manifest{}, false
	}
	for _, item := range pocket.Items {
		if item.ID != request.ItemID || len(item.LoadIDs) == 0 {
			continue
		}
		load, found := s.store.GetRuntimeManifest(item.LoadIDs[0])
		if !found {
			return Manifest{}, false
		}
		load.WorkerID = request.WorkerID
		if _, err := s.store.RegisterRuntimeManifest(load); err != nil {
			return Manifest{}, false
		}
		return load, true
	}
	return Manifest{}, false
}

func sameWorkerHandoffRequest(record packageprotocol.WorkerHandoffRecord, request packageprotocol.WorkerHandoffRequest) bool {
	return record.ID == request.RequestID && record.RequestID == request.RequestID &&
		record.IdempotencyKey == request.IdempotencyKey && record.WorkerID == request.WorkerID &&
		record.PackageID == request.PackageID && record.SourceNodeID == request.SourceNodeID &&
		record.TargetNodeID == request.TargetNodeID && record.PocketID == request.PocketID &&
		record.ItemID == request.ItemID && record.Mode == request.Mode
}

func workerSupportsCheckpoint(descriptor pluginprotocol.Descriptor) bool {
	return containsPluginCapability(descriptor.Capabilities, pluginprotocol.OperationCheckpointExport) &&
		containsPluginCapability(descriptor.Capabilities, pluginprotocol.OperationCheckpointImport)
}

func (s *Server) handleWorkerHandoffActivation(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/worker-handoffs/"), "/"), "/")
	if len(parts) == 2 && parts[1] == "cancel" {
		s.handleWorkerHandoffCancel(w, r)
		return
	}
	if len(parts) != 2 || parts[0] == "" || parts[1] != "activate" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input WorkerHandoffActivationInput
	if !decodeBody(w, r, &input) {
		return
	}
	if input.HandoffID != parts[0] {
		http.Error(w, "handoffId does not match the activation path", http.StatusBadRequest)
		return
	}
	record, err := s.activateWorkerHandoff(r.Context(), control, input)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, record, http.StatusOK)
}

func (s *Server) handleWorkerHandoffCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/worker-handoffs/"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "cancel" {
		http.NotFound(w, r)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input WorkerHandoffCancelInput
	if !decodeBody(w, r, &input) {
		return
	}
	if input.HandoffID != parts[0] {
		http.Error(w, "handoffId does not match the cancellation path", http.StatusBadRequest)
		return
	}
	record, err := s.cancelRemoteWorkerHandoff(r.Context(), control, input)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, record, http.StatusOK)
}

func (s *Server) cancelRemoteWorkerHandoff(ctx context.Context, control *ControlPlane, input WorkerHandoffCancelInput) (packageprotocol.WorkerHandoffRecord, error) {
	if strings.TrimSpace(input.HandoffID) == "" || strings.TrimSpace(input.SourceNodeID) == "" || strings.TrimSpace(input.Signature) == "" {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("handoffId, sourceNodeId, and signature are required")
	}
	source, entity, identity, err := s.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if err := verifyWorkerHandoffCancelSignature(source, input); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	record, err := control.GetWorkerHandoff(input.HandoffID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if record.SourceNodeID != input.SourceNodeID || record.TargetNodeID != identity.NodeID {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("Worker handoff cancellation does not match its record")
	}
	if record.Stage == packageprotocol.WorkerHandoffCancelled {
		return record, nil
	}
	if record.Stage != packageprotocol.WorkerHandoffPrepared {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("target Worker handoff is no longer cancellable")
	}
	if record.TargetLoadID != "" {
		load, found := s.store.GetRuntimeManifest(record.TargetLoadID)
		if found {
			state, stateFound := s.store.Get(load.ID)
			if stateFound && (state.Status == StatusRunning || state.Status == StatusStarting) {
				if _, err := s.supervisor.Stop(ctx, load); err != nil {
					return packageprotocol.WorkerHandoffRecord{}, fmt.Errorf("stop prepared target Worker: %w", err)
				}
			}
			s.store.SetDesiredStatus(load.ID, StatusStopped)
		}
	}
	cancelled, err := control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffCancelled, "prepared target Worker handoff cancelled", false)
	if err == nil {
		control.audit(entity.ID, "WORKER_HANDOFF_CANCELLED", record.ID, map[string]any{"workerId": record.WorkerID, "targetNodeId": record.TargetNodeID})
	}
	return cancelled, err
}

func (s *Server) activateWorkerHandoff(
	ctx context.Context,
	control *ControlPlane,
	input WorkerHandoffActivationInput,
) (packageprotocol.WorkerHandoffRecord, error) {
	if strings.TrimSpace(input.HandoffID) == "" || strings.TrimSpace(input.SourceNodeID) == "" || strings.TrimSpace(input.Signature) == "" {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("handoffId, sourceNodeId, and signature are required")
	}
	source, entity, identity, err := s.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if err := verifyWorkerHandoffActivationSignature(source, input); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	record, err := control.GetWorkerHandoff(input.HandoffID)
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if record.SourceNodeID != input.SourceNodeID || record.TargetNodeID != identity.NodeID {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("Worker handoff activation does not match its record")
	}
	if record.Stage == packageprotocol.WorkerHandoffCommitted {
		return record, nil
	}
	if record.Stage != packageprotocol.WorkerHandoffPrepared {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("Worker handoff is not prepared for activation")
	}
	if _, err := control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffSourceStopped, "source Worker stop confirmed", false); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	load, found := s.store.GetRuntimeManifest(record.TargetLoadID)
	if !found {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("target Worker Load is unavailable")
	}
	driver, err := s.supervisor.driverFor(load)
	if err != nil || driver.Kind != DriverProcess || driver.Package != record.PackageID {
		return packageprotocol.WorkerHandoffRecord{}, errors.New("target Worker Load no longer resolves to the requested Package")
	}
	authorizationRequest := packageprotocol.AuthorizationRequest{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: record.ID + ":apply",
		Action: pluginprotocol.OperationApply, Capability: "worker.apply", PackageID: record.PackageID,
		NodeID: identity.NodeID, WorkerID: record.WorkerID, PocketID: record.PocketID, ItemID: record.ItemID,
		ApprovalID: record.ApprovalID, CapabilityContext: append([]string(nil), load.Capabilities...),
	}
	authorization, err := packagekernel.BuildAuthorizationContext(authorizationRequest, packageprotocol.AuthorizationDecisionRecord{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: authorizationRequest.RequestID,
		Decision: packageprotocol.AuthorizationApproved, ApprovalID: record.ApprovalID,
		Reason: "approved Worker handoff activation",
	})
	if err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if record.Mode == packageprotocol.WorkerHandoffCheckpoint {
		checkpointAuthorization, checkpointErr := workerHandoffRecordCheckpointAuthorization(record, identity.NodeID, pluginprotocol.OperationCheckpointImport)
		if checkpointErr != nil {
			_, _ = control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffFailed, checkpointErr.Error(), false)
			return packageprotocol.WorkerHandoffRecord{}, checkpointErr
		}
		if checkpointErr = s.supervisor.importWorkerCheckpoint(ctx, load, driver, record.Checkpoint, &checkpointAuthorization); checkpointErr != nil {
			_, _ = control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffFailed, "Worker checkpoint import failed: "+checkpointErr.Error(), true)
			return packageprotocol.WorkerHandoffRecord{}, checkpointErr
		}
	}
	s.store.SetDesiredStatus(load.ID, StatusRunning)
	state, err := s.supervisor.startWorkerPackageWithAuthorization(ctx, load, driver, &authorization)
	if err != nil {
		_, _ = control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffFailed, err.Error(), true)
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	if state.Status != StatusRunning && state.Status != StatusStarting {
		reason := "target Worker did not remain running"
		_, _ = control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffFailed, reason, false)
		return packageprotocol.WorkerHandoffRecord{}, errors.New(reason)
	}
	if _, err := control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffTargetStarted, "target Worker started", false); err != nil {
		return packageprotocol.WorkerHandoffRecord{}, err
	}
	committed, err := control.UpdateWorkerHandoffStage(record.ID, packageprotocol.WorkerHandoffCommitted, "Worker handoff committed", false)
	if err == nil {
		control.audit(entity.ID, "WORKER_HANDOFF_COMMITTED", record.ID, map[string]any{
			"workerId": record.WorkerID, "sourceNodeId": record.SourceNodeID, "targetNodeId": record.TargetNodeID,
			"targetLoadId": record.TargetLoadID,
		})
	}
	return committed, err
}
