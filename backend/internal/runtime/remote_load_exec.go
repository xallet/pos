package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/google/uuid"
)

const (
	maxRemoteExecArguments = 32
	maxRemoteExecBytes     = 8 << 10
)

func (s *Server) handleLoadExec(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Command    []string `json:"command"`
		Replica    int      `json:"replica,omitempty"`
		GrantID    string   `json:"grantId,omitempty"`
		ApprovalID string   `json:"approvalId,omitempty"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if err := validateRemoteExecCommand(input.Command); err != nil {
		routingError(w, err)
		return
	}
	placement, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	if input.Replica < 0 {
		http.Error(w, "replica must be zero or greater", http.StatusBadRequest)
		return
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		routingError(w, err)
		return
	}
	if placement.TargetNodeID == identity.NodeID {
		result, execErr := s.executeContainerLoad(r.Context(), load, input.Replica, input.Command)
		if execErr != nil {
			routingError(w, execErr)
			return
		}
		writeJSON(w, result, http.StatusOK)
		return
	}
	approval, authorized, err := control.AuthorizePocketAction(
		load, placement, "exec", input.GrantID, input.ApprovalID,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	if !authorized {
		writeJSON(w, approval, http.StatusAccepted)
		return
	}
	result, err := s.dispatchRemoteLoadExec(r.Context(), control, placement, approval, input.Replica, input.Command)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, result, http.StatusOK)
}

func (s *Server) dispatchRemoteLoadExec(
	ctx context.Context,
	control *ControlPlane,
	placement LoadPlacement,
	approval LoadApproval,
	replica int,
	command []string,
) (RemoteLoadExecResult, error) {
	endpoints, err := control.ListEndpoints(placement.TargetNodeID)
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	endpointURL := ""
	for _, endpoint := range endpoints {
		if endpoint.Enabled && endpoint.Capability == "runtime.load.control" {
			endpointURL = strings.TrimRight(endpoint.URL, "/") + "/exec"
			break
		}
	}
	if endpointURL == "" {
		return RemoteLoadExecResult{}, errors.New("target host has no enabled runtime.load.control endpoint")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return RemoteLoadExecResult{}, errors.New("local node has no valid signing key")
	}
	input := RemoteLoadExecInput{
		SourceNodeID: identity.NodeID, LoadID: placement.LoadID, PocketID: placement.PocketID,
		PlacementRevision: placement.Revision, ApprovalID: approval.ID, Replica: replica,
		Command: append([]string(nil), command...), Nonce: uuid.NewString(), Approval: &approval,
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadExecSigningPayload(input))),
	)
	payload, err := json.Marshal(input)
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(payload))
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return RemoteLoadExecResult{}, errors.New(strings.TrimSpace(string(body)))
	}
	var result RemoteLoadExecResult
	if err := json.Unmarshal(body, &result); err != nil {
		return RemoteLoadExecResult{}, err
	}
	return result, nil
}

func (s *Server) handleRemoteLoadExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input RemoteLoadExecInput
	if !decodeBody(w, r, &input) {
		return
	}
	if input.SourceNodeID == "" || input.LoadID == "" || input.PlacementRevision <= 0 ||
		input.ApprovalID == "" || input.Nonce == "" || input.Signature == "" {
		http.Error(w, "sourceNodeId, loadId, placementRevision, approvalId, nonce, and signature are required", http.StatusBadRequest)
		return
	}
	if err := validateRemoteExecCommand(input.Command); err != nil {
		routingError(w, err)
		return
	}
	source, entity, identity, err := s.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := verifyRemoteLoadExecSignature(source, input); err != nil {
		routingError(w, err)
		return
	}
	placement, err := control.GetLoadPlacement(input.LoadID)
	if err != nil {
		routingError(w, err)
		return
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID ||
		placement.Revision != input.PlacementRevision || placement.PocketID != input.PocketID {
		http.Error(w, "remote load exec request does not match the current local placement", http.StatusBadRequest)
		return
	}
	load, ok := s.store.GetRuntimeManifest(input.LoadID)
	if !ok {
		http.Error(w, "load not found", http.StatusNotFound)
		return
	}
	approval, err := resolveRemoteLoadExecApproval(control, input)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := validateLoadApproval(approval, load, placement, "exec"); err != nil || approval.Status != LoadApprovalApproved {
		http.Error(w, "load exec access is not approved", http.StatusForbidden)
		return
	}
	_ = control.remoteLoadNonceRepository().PruneRemoteLoadLogNonces(control.now().Add(-24 * time.Hour))
	inserted, err := control.remoteLoadNonceRepository().RecordRemoteLoadLogNonce(packagekernel.RemoteLoadNonce{
		Nonce: "exec:" + input.Nonce, SourceNodeID: source.NodeID, LoadID: load.ID, CreatedAt: control.now(),
	})
	if err != nil {
		routingError(w, err)
		return
	}
	if !inserted {
		http.Error(w, "remote load exec request was already used", http.StatusConflict)
		return
	}
	result, err := s.executeContainerLoad(r.Context(), load, input.Replica, input.Command)
	if err != nil {
		routingError(w, err)
		return
	}
	control.audit(entity.ID, "REMOTE_LOAD_EXECUTED", load.ID, map[string]any{
		"sourceNodeId": source.NodeID, "approvalId": approval.ID, "replica": result.Replica,
		"commandDigest": remoteExecCommandDigest(input.Command), "argumentCount": len(input.Command),
	})
	writeJSON(w, result, http.StatusOK)
}

func (s *Server) executeContainerLoad(ctx context.Context, load Manifest, replica int, command []string) (RemoteLoadExecResult, error) {
	if err := validateRemoteExecCommand(command); err != nil {
		return RemoteLoadExecResult{}, err
	}
	pocketID := load.ID
	if load.ApplicationID != "" {
		pocketID = load.ApplicationID
	}
	record, err := s.store.GetPocketRuntime(pocketID)
	if err != nil {
		return RemoteLoadExecResult{}, fmt.Errorf("load is not a running Container: %w", err)
	}
	if replica <= 0 {
		replica = 1
	}
	for _, instance := range record.Loads {
		if instance.Replica != replica || (load.ApplicationID != "" && instance.ServiceID != load.ServiceID) {
			continue
		}
		if instance.Status != LoadRunning {
			return RemoteLoadExecResult{}, fmt.Errorf("Container replica %d is not running", replica)
		}
		engine, ok := s.supervisor.containerEngines.Get(instance.EngineID)
		if !ok {
			return RemoteLoadExecResult{}, fmt.Errorf("engine adapter %s is unavailable", instance.EngineID)
		}
		if err := requireXRIOperation(engine, XRIOperationExec); err != nil {
			return RemoteLoadExecResult{}, err
		}
		operator, ok := engine.(ContainerOperator)
		if !ok {
			return RemoteLoadExecResult{}, fmt.Errorf("engine %s does not support Container exec", instance.EngineID)
		}
		output, err := operator.Exec(ctx, engineInstanceForLoad(instance), command)
		if err != nil {
			return RemoteLoadExecResult{}, err
		}
		identity, identityErr := s.store.LocalIdentity()
		if identityErr != nil {
			return RemoteLoadExecResult{}, identityErr
		}
		return RemoteLoadExecResult{LoadID: load.ID, PocketID: pocketID, NodeID: identity.NodeID, Replica: replica, Output: output, ObservedAt: time.Now().UTC()}, nil
	}
	return RemoteLoadExecResult{}, fmt.Errorf("Container replica %d not found", replica)
}

func resolveRemoteLoadExecApproval(control *ControlPlane, input RemoteLoadExecInput) (LoadApproval, error) {
	approval, err := control.GetLoadApproval(input.ApprovalID)
	if err == nil {
		return approval, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return LoadApproval{}, err
	}
	if input.Approval == nil || input.Approval.ID != input.ApprovalID || input.Approval.Status != LoadApprovalApproved {
		return LoadApproval{}, errors.New("approved authorization is unavailable on the target host")
	}
	if err := control.applyLoadApproval(*input.Approval); err != nil {
		return LoadApproval{}, err
	}
	return *input.Approval, nil
}

func verifyRemoteLoadExecSignature(source NodeRecord, input RemoteLoadExecInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("remote exec source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(remoteLoadExecSigningPayload(input)), signature) {
		return errors.New("invalid remote load exec signature")
	}
	return nil
}

func remoteLoadExecSigningPayload(input RemoteLoadExecInput) string {
	command, _ := json.Marshal(input.Command)
	approval, _ := json.Marshal(input.Approval)
	return strings.Join([]string{
		"xallet-remote-load-exec-v1", input.SourceNodeID, input.LoadID, input.PocketID,
		strconv.Itoa(input.PlacementRevision), strconv.Itoa(input.Replica), input.ApprovalID,
		string(command), input.Nonce, string(approval),
	}, "\n")
}

func validateRemoteExecCommand(command []string) error {
	if len(command) == 0 || len(command) > maxRemoteExecArguments {
		return fmt.Errorf("command must contain between 1 and %d arguments", maxRemoteExecArguments)
	}
	total := 0
	for _, argument := range command {
		if argument == "" || strings.IndexByte(argument, 0) >= 0 {
			return errors.New("command arguments must be non-empty and cannot contain NUL")
		}
		total += len(argument)
	}
	if total > maxRemoteExecBytes {
		return fmt.Errorf("command arguments exceed %d bytes", maxRemoteExecBytes)
	}
	return nil
}

func remoteExecCommandDigest(command []string) string {
	encoded, _ := json.Marshal(command)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
