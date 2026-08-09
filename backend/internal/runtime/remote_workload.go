package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *Server) handleWorkloadPlacementDispatch(w http.ResponseWriter, r *http.Request, workload Manifest) {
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
		DesiredStatus WorkloadStatus `json:"desiredStatus"`
		GrantID       string         `json:"grantId,omitempty"`
		ApprovalID    string         `json:"approvalId,omitempty"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.DesiredStatus != StatusRunning && input.DesiredStatus != StatusStopped {
		http.Error(w, "desiredStatus must be running or stopped", http.StatusBadRequest)
		return
	}
	placement, err := control.GetWorkloadPlacement(workload.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	action := remoteWorkloadAction(input.DesiredStatus)
	approval, authorized, err := control.AuthorizePocketAction(
		workload, placement, action, input.GrantID, input.ApprovalID,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	if !authorized {
		writeJSON(w, approval, http.StatusAccepted)
		return
	}
	record, err := s.dispatchRemoteWorkloadCommand(
		r.Context(), control, workload.ID, input.DesiredStatus, approval.ID,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, record, http.StatusAccepted)
}

func (s *Server) dispatchRemoteWorkloadCommand(
	ctx context.Context,
	control *ControlPlane,
	workloadID string,
	desired WorkloadStatus,
	approvalID string,
) (RemoteWorkloadCommandRecord, error) {
	placement, err := control.GetWorkloadPlacement(workloadID)
	if err != nil {
		return RemoteWorkloadCommandRecord{}, err
	}
	endpoints, err := control.ListEndpoints(placement.TargetNodeID)
	if err != nil {
		return RemoteWorkloadCommandRecord{}, err
	}
	endpointURL := ""
	for _, endpoint := range endpoints {
		if endpoint.Enabled && endpoint.Capability == "runtime.workload.control" {
			endpointURL = endpoint.URL
			break
		}
	}
	if endpointURL == "" {
		return RemoteWorkloadCommandRecord{}, errors.New("target host has no enabled runtime.workload.control endpoint")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return RemoteWorkloadCommandRecord{}, err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return RemoteWorkloadCommandRecord{}, errors.New("local node has no valid signing key")
	}
	command := RemoteWorkloadCommandInput{
		SourceNodeID:      identity.NodeID,
		WorkloadID:        workloadID,
		LoadID:            placement.LoadID,
		PocketID:          placement.PocketID,
		PlacementRevision: placement.Revision,
		DesiredStatus:     desired,
		ApprovalID:        approvalID,
		IdempotencyKey:    remoteWorkloadIdempotencyKey(workloadID, placement.Revision, desired, approvalID),
	}
	command.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteWorkloadCommandSigningPayload(command))),
	)
	payload, err := json.Marshal(command)
	if err != nil {
		return RemoteWorkloadCommandRecord{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(payload))
	if err != nil {
		return RemoteWorkloadCommandRecord{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return RemoteWorkloadCommandRecord{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return RemoteWorkloadCommandRecord{}, errors.New(strings.TrimSpace(string(body)))
	}
	var record RemoteWorkloadCommandRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return RemoteWorkloadCommandRecord{}, err
	}
	return record, nil
}

func (s *Server) handleRemoteWorkloadCommand(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/loads" {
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
	var input RemoteWorkloadCommandInput
	if !decodeBody(w, r, &input) {
		return
	}
	record, duplicate, err := s.acceptRemoteWorkloadCommand(r.Context(), control, input)
	if err != nil {
		routingError(w, err)
		return
	}
	status := http.StatusAccepted
	if duplicate {
		status = http.StatusOK
	}
	writeJSON(w, record, status)
}

func (s *Server) handleWorkloadPlacementLogs(w http.ResponseWriter, r *http.Request, workload Manifest) {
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
		GrantID    string `json:"grantId,omitempty"`
		ApprovalID string `json:"approvalId,omitempty"`
		Tail       int    `json:"tail,omitempty"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	placement, err := control.GetWorkloadPlacement(workload.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		routingError(w, err)
		return
	}
	if placement.TargetNodeID == identity.NodeID {
		tail := input.Tail
		if tail <= 0 {
			tail = 200
		}
		if tail > 1000 {
			tail = 1000
		}
		writeJSON(w, RemoteWorkloadLogResult{
			WorkloadID: workload.ID,
			LoadID:     placement.LoadID,
			PocketID:   placement.PocketID,
			NodeID:     identity.NodeID,
			Logs:       s.collectWorkloadLogs(r.Context(), workload, tail),
			ObservedAt: control.now(),
		}, http.StatusOK)
		return
	}
	approval, authorized, err := control.AuthorizePocketAction(
		workload, placement, "logs", input.GrantID, input.ApprovalID,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	if !authorized {
		writeJSON(w, approval, http.StatusAccepted)
		return
	}
	result, err := s.fetchRemoteWorkloadLogs(
		r.Context(), control, placement, approval.ID, input.Tail,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, result, http.StatusOK)
}

func (s *Server) fetchRemoteWorkloadLogs(
	ctx context.Context,
	control *ControlPlane,
	placement WorkloadPlacement,
	approvalID string,
	tail int,
) (RemoteWorkloadLogResult, error) {
	endpoints, err := control.ListEndpoints(placement.TargetNodeID)
	if err != nil {
		return RemoteWorkloadLogResult{}, err
	}
	endpointURL := ""
	for _, endpoint := range endpoints {
		if endpoint.Enabled && endpoint.Capability == "runtime.workload.control" {
			endpointURL = strings.TrimRight(endpoint.URL, "/") + "/logs"
			break
		}
	}
	if endpointURL == "" {
		return RemoteWorkloadLogResult{}, errors.New("target host has no enabled runtime.workload.control endpoint")
	}
	if tail <= 0 {
		tail = 200
	}
	if tail > 1000 {
		tail = 1000
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return RemoteWorkloadLogResult{}, err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return RemoteWorkloadLogResult{}, errors.New("local node has no valid signing key")
	}
	input := RemoteWorkloadLogInput{
		SourceNodeID:      identity.NodeID,
		WorkloadID:        placement.WorkloadID,
		PlacementRevision: placement.Revision,
		ApprovalID:        approvalID,
		Tail:              tail,
		Nonce:             uuid.NewString(),
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteWorkloadLogSigningPayload(input))),
	)
	payload, err := json.Marshal(input)
	if err != nil {
		return RemoteWorkloadLogResult{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(payload))
	if err != nil {
		return RemoteWorkloadLogResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return RemoteWorkloadLogResult{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return RemoteWorkloadLogResult{}, errors.New(strings.TrimSpace(string(body)))
	}
	var result RemoteWorkloadLogResult
	if err := json.Unmarshal(body, &result); err != nil {
		return RemoteWorkloadLogResult{}, err
	}
	return result, nil
}

func (s *Server) handleRemoteWorkloadLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input RemoteWorkloadLogInput
	if !decodeBody(w, r, &input) {
		return
	}
	if input.SourceNodeID == "" || input.WorkloadID == "" || input.PlacementRevision <= 0 ||
		input.ApprovalID == "" || input.Nonce == "" || input.Signature == "" {
		http.Error(w, "sourceNodeId, workloadId, placementRevision, approvalId, nonce, and signature are required", http.StatusBadRequest)
		return
	}
	if input.Tail <= 0 || input.Tail > 1000 {
		http.Error(w, "tail must be between 1 and 1000", http.StatusBadRequest)
		return
	}
	source, entity, identity, err := s.validateRemoteWorkloadSource(control, input.SourceNodeID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := verifyRemoteWorkloadLogSignature(source, input); err != nil {
		routingError(w, err)
		return
	}
	placement, err := control.GetWorkloadPlacement(input.WorkloadID)
	if err != nil {
		routingError(w, err)
		return
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID ||
		placement.Revision != input.PlacementRevision ||
		(input.LoadID != "" && input.LoadID != placement.LoadID) ||
		(input.PocketID != "" && input.PocketID != placement.PocketID) {
		http.Error(w, "remote workload log request does not match the current local placement", http.StatusBadRequest)
		return
	}
	workload, ok := s.store.GetRuntimeManifest(input.WorkloadID)
	if !ok {
		http.Error(w, "workload not found", http.StatusNotFound)
		return
	}
	approval, err := control.GetWorkloadApproval(input.ApprovalID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := validateWorkloadApproval(approval, workload, placement, "logs"); err != nil ||
		approval.Status != WorkloadApprovalApproved {
		http.Error(w, "workload log access is not approved", http.StatusForbidden)
		return
	}
	_, _ = control.db.Exec(
		`DELETE FROM remote_workload_log_nonces WHERE created_at<?`,
		timeText(control.now().Add(-24*time.Hour)),
	)
	if _, err := control.db.Exec(
		`INSERT INTO remote_workload_log_nonces(nonce,source_node_id,workload_id,created_at) VALUES(?,?,?,?)`,
		input.Nonce, source.NodeID, workload.ID, timeText(control.now()),
	); err != nil {
		http.Error(w, "remote workload log request was already used", http.StatusConflict)
		return
	}
	logs := s.collectWorkloadLogs(r.Context(), workload, input.Tail)
	control.audit(entity.ID, "REMOTE_WORKLOAD_LOGS_READ", workload.ID, map[string]any{
		"sourceNodeId": source.NodeID,
		"approvalId":   approval.ID,
		"tail":         input.Tail,
	})
	writeJSON(w, RemoteWorkloadLogResult{
		WorkloadID: workload.ID,
		LoadID:     placement.LoadID,
		PocketID:   placement.PocketID,
		NodeID:     identity.NodeID,
		Logs:       logs,
		ObservedAt: control.now(),
	}, http.StatusOK)
}

func (s *Server) validateRemoteWorkloadSource(
	control *ControlPlane,
	sourceNodeID string,
) (NodeRecord, Entity, LocalNodeIdentityView, error) {
	entity, err := control.GetEntity()
	if err != nil {
		return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, err
	}
	source, ok := s.store.GetNode(sourceNodeID)
	if !ok {
		return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, ErrNodeNotFound
	}
	if source.EntityID != entity.ID || !nodeHasRole(source, NodeRoleHost) ||
		(source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted) {
		return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, ErrNodeNotTrusted
	}
	if entity.CoordinatorNodeID != "" {
		if entity.CoordinatorNodeID != source.NodeID {
			return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, errors.New("remote workload request must be signed by the entity coordinator")
		}
	} else if trustedHostCount(s.store.ListNodes(), entity.ID) > 1 {
		return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, errors.New("entity coordinator is required before remote workload requests can execute")
	}
	identity, err := s.store.LocalIdentity()
	return source, entity, identity, err
}

func verifyRemoteWorkloadLogSignature(source NodeRecord, input RemoteWorkloadLogInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("remote log source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(
		ed25519.PublicKey(publicKey),
		[]byte(remoteWorkloadLogSigningPayload(input)),
		signature,
	) {
		return errors.New("invalid remote workload log signature")
	}
	return nil
}

func remoteWorkloadLogSigningPayload(input RemoteWorkloadLogInput) string {
	parts := []string{
		"xallet-remote-workload-logs-v1",
		input.SourceNodeID,
		input.WorkloadID,
	}
	if input.LoadID != "" || input.PocketID != "" {
		parts = append(parts, input.LoadID, input.PocketID)
	}
	parts = append(parts,
		strconv.Itoa(input.PlacementRevision),
		input.ApprovalID,
		strconv.Itoa(input.Tail),
		input.Nonce,
	)
	return strings.Join(parts, "\n")
}

func (s *Server) collectWorkloadLogs(ctx context.Context, workload Manifest, tail int) []string {
	state, _ := s.store.Get(workload.ID)
	logs := append([]string(nil), state.Logs...)
	if len(logs) > tail {
		logs = logs[len(logs)-tail:]
	}
	if driver, err := s.supervisor.driverFor(workload); err == nil && driver.Kind == DriverOCI {
		if output, err := s.supervisor.ociLogs(ctx, workload.ID, tail); err == nil && strings.TrimSpace(output) != "" {
			logs = append(logs, output)
		}
	}
	return logs
}

func (s *Server) acceptRemoteWorkloadCommand(
	ctx context.Context,
	control *ControlPlane,
	input RemoteWorkloadCommandInput,
) (RemoteWorkloadCommandRecord, bool, error) {
	if input.SourceNodeID == "" || input.WorkloadID == "" || input.PlacementRevision <= 0 ||
		input.IdempotencyKey == "" || input.Signature == "" {
		return RemoteWorkloadCommandRecord{}, false, errors.New("sourceNodeId, workloadId, placementRevision, idempotencyKey, and signature are required")
	}
	if _, err := uuid.Parse(input.WorkloadID); err != nil {
		return RemoteWorkloadCommandRecord{}, false, errors.New("workloadId must be a UUID")
	}
	if input.DesiredStatus != StatusRunning && input.DesiredStatus != StatusStopped {
		return RemoteWorkloadCommandRecord{}, false, errors.New("desiredStatus must be running or stopped")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return RemoteWorkloadCommandRecord{}, false, err
	}
	source, ok := s.store.GetNode(input.SourceNodeID)
	if !ok {
		return RemoteWorkloadCommandRecord{}, false, ErrNodeNotFound
	}
	if source.EntityID != entity.ID || !nodeHasRole(source, NodeRoleHost) ||
		(source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted) {
		return RemoteWorkloadCommandRecord{}, false, ErrNodeNotTrusted
	}
	if entity.CoordinatorNodeID != "" {
		if entity.CoordinatorNodeID != source.NodeID {
			return RemoteWorkloadCommandRecord{}, false, errors.New("remote workload command must be signed by the entity coordinator")
		}
	} else if trustedHostCount(s.store.ListNodes(), entity.ID) > 1 {
		return RemoteWorkloadCommandRecord{}, false, errors.New("entity coordinator is required before remote workload commands can execute")
	}
	if err := verifyRemoteWorkloadCommandSignature(source, input); err != nil {
		return RemoteWorkloadCommandRecord{}, false, err
	}
	if existing, err := control.GetRemoteWorkloadCommand(input.IdempotencyKey); err == nil {
		if existing.SourceNodeID != input.SourceNodeID ||
			existing.WorkloadID != input.WorkloadID ||
			existing.PlacementRevision != input.PlacementRevision ||
			existing.DesiredStatus != input.DesiredStatus ||
			existing.ApprovalID != input.ApprovalID {
			return RemoteWorkloadCommandRecord{}, false, errors.New("idempotency key was already used for another command")
		}
		if existing.Status == "accepted" {
			if err := s.activateRemoteWorkloadCommand(control, &existing); err != nil {
				return RemoteWorkloadCommandRecord{}, false, err
			}
		}
		return existing, true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return RemoteWorkloadCommandRecord{}, false, err
	}

	placement, err := control.GetWorkloadPlacement(input.WorkloadID)
	if err != nil {
		return RemoteWorkloadCommandRecord{}, false, err
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return RemoteWorkloadCommandRecord{}, false, err
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID ||
		placement.Revision != input.PlacementRevision ||
		(input.LoadID != "" && input.LoadID != placement.LoadID) ||
		(input.PocketID != "" && input.PocketID != placement.PocketID) {
		return RemoteWorkloadCommandRecord{}, false, errors.New("remote workload command does not match the current local placement")
	}
	manifest, ok := s.catalog.GetByServiceID(placement.ServiceID)
	if !ok {
		return RemoteWorkloadCommandRecord{}, false, errors.New("target host does not have the service definition")
	}
	driver, err := s.supervisor.driverFor(manifest)
	if err != nil || driver.Kind != DriverOCI {
		return RemoteWorkloadCommandRecord{}, false, errors.New("target service definition is not an OCI workload")
	}
	if source.NodeID != identity.NodeID {
		if input.ApprovalID == "" {
			return RemoteWorkloadCommandRecord{}, false, errors.New("off-device remote workload command requires approvalId")
		}
		approval, err := control.GetWorkloadApproval(input.ApprovalID)
		if err != nil {
			return RemoteWorkloadCommandRecord{}, false, err
		}
		if err := validateWorkloadApproval(
			approval, manifestWithID(manifest, placement.WorkloadID), placement,
			remoteWorkloadAction(input.DesiredStatus),
		); err != nil {
			return RemoteWorkloadCommandRecord{}, false, err
		}
		if approval.Status != WorkloadApprovalApproved {
			return RemoteWorkloadCommandRecord{}, false, errors.New("workload approval is not approved")
		}
	}
	inventories := s.engines.List()
	if len(inventories) == 0 {
		inventories = s.engines.ProbeAll(ctx)
	}
	if !engineAvailable(inventories, placement.EngineID) {
		return RemoteWorkloadCommandRecord{}, false, errors.New("placed engine is not available on the target host")
	}

	now := time.Now().UTC()
	record := RemoteWorkloadCommandRecord{
		ID:                routingID("remote"),
		SourceNodeID:      source.NodeID,
		TargetNodeID:      identity.NodeID,
		WorkloadID:        placement.WorkloadID,
		LoadID:            placement.LoadID,
		PocketID:          placement.PocketID,
		ServiceID:         placement.ServiceID,
		EngineID:          placement.EngineID,
		PlacementRevision: placement.Revision,
		DesiredStatus:     input.DesiredStatus,
		ApprovalID:        input.ApprovalID,
		IdempotencyKey:    input.IdempotencyKey,
		Status:            "accepted",
		AcceptedAt:        now,
	}
	if err := control.SaveRemoteWorkloadCommand(record); err != nil {
		return RemoteWorkloadCommandRecord{}, false, err
	}
	control.audit(entity.ID, "REMOTE_WORKLOAD_COMMAND_ACCEPTED", record.ID, map[string]any{
		"workloadId":        record.WorkloadID,
		"loadId":            record.LoadID,
		"pocketId":          record.PocketID,
		"sourceNodeId":      record.SourceNodeID,
		"targetNodeId":      record.TargetNodeID,
		"placementRevision": record.PlacementRevision,
		"desiredStatus":     record.DesiredStatus,
		"approvalId":        record.ApprovalID,
	})
	if err := s.activateRemoteWorkloadCommand(control, &record); err != nil {
		return RemoteWorkloadCommandRecord{}, false, err
	}
	return record, false, nil
}

func (s *Server) activateRemoteWorkloadCommand(
	control *ControlPlane,
	record *RemoteWorkloadCommandRecord,
) error {
	placement, err := control.GetWorkloadPlacement(record.WorkloadID)
	if err != nil {
		return err
	}
	definition, ok := s.catalog.GetByServiceID(record.ServiceID)
	if !ok {
		return errors.New("target host does not have the service definition")
	}
	workload, err := runtimeManifestForPlacement(definition, placement, s.host)
	if err != nil {
		return err
	}
	if _, err := s.store.RegisterRuntimeManifest(workload); err != nil {
		return err
	}
	if _, acquired, err := control.AcquireWorkloadLease(workload.ID); err != nil {
		return err
	} else if !acquired {
		return errors.New("workload execution lease is held by another host")
	}
	if _, err := s.supervisor.SetDesired(workload, record.DesiredStatus); err != nil {
		return err
	}
	if state, ok := s.store.Get(workload.ID); ok {
		_, _, _ = control.PublishLocalWorkloadObservation(state)
	}
	record.Status = "desired-recorded"
	return control.UpdateRemoteWorkloadCommandStatus(record.ID, record.Status)
}

func runtimeManifestForPlacement(
	definition Manifest,
	placement WorkloadPlacement,
	host HostKind,
) (Manifest, error) {
	target, ok := definition.Hosts[host]
	if !ok || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverOCI {
		return Manifest{}, errors.New("target service definition is not enabled for OCI on this host")
	}
	driver := *target.Driver
	driver.Engine = cloneEnginePlacement(target.Driver.Engine)
	driver.Engine.Pin = placement.EngineID
	driver.Engine.Prefer = nil
	driver.Engine.Avoid = nil
	target.Driver = &driver
	hosts := make(map[HostKind]HostTarget, len(definition.Hosts))
	for hostID, hostTarget := range definition.Hosts {
		hosts[hostID] = hostTarget
	}
	hosts[host] = target
	definition.ID = placement.WorkloadID
	definition.Hosts = hosts
	return definition, nil
}

func engineAvailable(inventories []EngineInventory, engineID EngineID) bool {
	for _, inventory := range inventories {
		if inventory.EngineID == engineID && inventory.Available {
			return true
		}
	}
	return false
}

func trustedHostCount(nodes []NodeRecord, entityID string) int {
	count := 0
	for _, node := range nodes {
		if node.EntityID == entityID && nodeHasRole(node, NodeRoleHost) &&
			(node.TrustLevel == NodeTrustPaired || node.TrustLevel == NodeTrustTrusted) {
			count++
		}
	}
	return count
}

func verifyRemoteWorkloadCommandSignature(source NodeRecord, input RemoteWorkloadCommandInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("remote command source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(remoteWorkloadCommandSigningPayload(input)), signature) {
		return errors.New("invalid remote workload command signature")
	}
	return nil
}

func remoteWorkloadCommandSigningPayload(input RemoteWorkloadCommandInput) string {
	parts := []string{
		"xallet-remote-workload-v1",
		input.SourceNodeID,
		input.WorkloadID,
	}
	if input.LoadID != "" || input.PocketID != "" {
		parts = append(parts, input.LoadID, input.PocketID)
	}
	parts = append(parts,
		strconv.Itoa(input.PlacementRevision),
		string(input.DesiredStatus),
		input.ApprovalID,
		input.IdempotencyKey,
	)
	return strings.Join(parts, "\n")
}

func remoteWorkloadIdempotencyKey(workloadID string, revision int, desired WorkloadStatus, approvalID string) string {
	return "remote-workload:" + workloadID + ":" + strconv.Itoa(revision) + ":" + string(desired) + ":" + approvalID
}

func remoteWorkloadAction(desired WorkloadStatus) string {
	if desired == StatusStopped {
		return "stop"
	}
	return "start"
}

func manifestWithID(value Manifest, workloadID string) Manifest {
	value.ID = workloadID
	return value
}

func (c *ControlPlane) SaveRemoteWorkloadCommand(value RemoteWorkloadCommandRecord) error {
	_, err := c.db.Exec(
		`INSERT INTO remote_workload_commands(id,source_node_id,target_node_id,workload_id,load_id,pocket_id,service_id,engine_id,placement_revision,desired_status,approval_id,idempotency_key,status,accepted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID,
		value.SourceNodeID,
		value.TargetNodeID,
		value.WorkloadID,
		value.LoadID,
		value.PocketID,
		value.ServiceID,
		value.EngineID,
		value.PlacementRevision,
		value.DesiredStatus,
		value.ApprovalID,
		value.IdempotencyKey,
		value.Status,
		timeText(value.AcceptedAt),
	)
	return err
}

func (c *ControlPlane) GetRemoteWorkloadCommand(idempotencyKey string) (RemoteWorkloadCommandRecord, error) {
	var value RemoteWorkloadCommandRecord
	var accepted string
	err := c.db.QueryRow(
		`SELECT id,source_node_id,target_node_id,workload_id,load_id,pocket_id,service_id,engine_id,placement_revision,desired_status,approval_id,idempotency_key,status,accepted_at FROM remote_workload_commands WHERE idempotency_key=?`,
		idempotencyKey,
	).Scan(
		&value.ID,
		&value.SourceNodeID,
		&value.TargetNodeID,
		&value.WorkloadID,
		&value.LoadID,
		&value.PocketID,
		&value.ServiceID,
		&value.EngineID,
		&value.PlacementRevision,
		&value.DesiredStatus,
		&value.ApprovalID,
		&value.IdempotencyKey,
		&value.Status,
		&accepted,
	)
	if err != nil {
		return value, err
	}
	value.AcceptedAt = parseTime(accepted)
	return value, nil
}

func (c *ControlPlane) UpdateRemoteWorkloadCommandStatus(id, status string) error {
	_, err := c.db.Exec(`UPDATE remote_workload_commands SET status=? WHERE id=?`, status, id)
	return err
}
