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
	"strconv"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/google/uuid"
)

func (s *Server) handleLoadPlacementDispatch(w http.ResponseWriter, r *http.Request, load Manifest) {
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
		DesiredStatus LoadStatus `json:"desiredStatus"`
		GrantID       string     `json:"grantId,omitempty"`
		ApprovalID    string     `json:"approvalId,omitempty"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.DesiredStatus != StatusRunning && input.DesiredStatus != StatusStopped {
		http.Error(w, "desiredStatus must be running or stopped", http.StatusBadRequest)
		return
	}
	placement, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	action := remoteLoadAction(input.DesiredStatus)
	approval, authorized, err := control.AuthorizePocketAction(
		load, placement, action, input.GrantID, input.ApprovalID,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	if !authorized {
		writeJSON(w, approval, http.StatusAccepted)
		return
	}
	record, err := s.dispatchRemoteLoadCommand(
		r.Context(), control, load.ID, input.DesiredStatus, approval.ID,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, record, http.StatusAccepted)
}

func (s *Server) dispatchRemoteLoadCommand(
	ctx context.Context,
	control *ControlPlane,
	loadID string,
	desired LoadStatus,
	approvalID string,
) (RemoteLoadCommandRecord, error) {
	placement, err := control.GetLoadPlacement(loadID)
	if err != nil {
		return RemoteLoadCommandRecord{}, err
	}
	if err := control.ValidateGuestLoadPlacement(placement); err != nil {
		return RemoteLoadCommandRecord{}, fmt.Errorf("guest execution is unavailable: %w", err)
	}
	endpoints, err := control.ListEndpoints(placement.TargetNodeID)
	if err != nil {
		return RemoteLoadCommandRecord{}, err
	}
	endpointURL := ""
	for _, endpoint := range endpoints {
		if endpoint.Enabled && endpoint.Capability == "runtime.load.control" {
			endpointURL = endpoint.URL
			break
		}
	}
	if endpointURL == "" {
		return RemoteLoadCommandRecord{}, errors.New("target host has no enabled runtime.load.control endpoint")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return RemoteLoadCommandRecord{}, err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return RemoteLoadCommandRecord{}, errors.New("local node has no valid signing key")
	}
	command := RemoteLoadCommandInput{
		SourceNodeID:      identity.NodeID,
		LoadID:            placement.LoadID,
		PocketID:          placement.PocketID,
		GuestComputerID:   placement.GuestComputerID,
		PlacementRevision: placement.Revision,
		Placement:         &placement,
		DesiredStatus:     desired,
		ApprovalID:        approvalID,
		IdempotencyKey:    remoteLoadIdempotencyKey(loadID, placement.GuestComputerID, placement.Revision, desired, approvalID),
	}
	if pocketID, item, scoped := s.store.loadPocketItemContext(placement.LoadID); scoped &&
		pocketItemOwnsLoadID(pocketID, item, placement.LoadID) {
		if pocketID != placement.PocketID {
			return RemoteLoadCommandRecord{}, errors.New("Pocket Item does not match remote load placement")
		}
		pocket, found := s.store.GetPocketRecord(pocketID)
		if !found {
			return RemoteLoadCommandRecord{}, errors.New("Pocket intent is unavailable for remote placement")
		}
		intent := pocketIntentFromRecord(pocket)
		command.PocketScoped = true
		command.PocketIntent = &intent
	}
	if approvalID != "" {
		approval, err := control.GetLoadApproval(approvalID)
		if err != nil {
			return RemoteLoadCommandRecord{}, err
		}
		command.Approval = &approval
	}
	command.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadCommandSigningPayload(command))),
	)
	payload, err := json.Marshal(command)
	if err != nil {
		return RemoteLoadCommandRecord{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(payload))
	if err != nil {
		return RemoteLoadCommandRecord{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return RemoteLoadCommandRecord{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return RemoteLoadCommandRecord{}, errors.New(strings.TrimSpace(string(body)))
	}
	var record RemoteLoadCommandRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return RemoteLoadCommandRecord{}, err
	}
	return record, nil
}

func (s *Server) handleRemoteLoadCommand(w http.ResponseWriter, r *http.Request) {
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
	var input RemoteLoadCommandInput
	if !decodeBody(w, r, &input) {
		return
	}
	record, duplicate, err := s.acceptRemoteLoadCommand(r.Context(), control, input)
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

func (s *Server) handleLoadPlacementLogs(w http.ResponseWriter, r *http.Request, load Manifest) {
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
	placement, err := control.GetLoadPlacement(load.ID)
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
		writeJSON(w, RemoteLoadLogResult{
			LoadID:     placement.LoadID,
			PocketID:   placement.PocketID,
			NodeID:     identity.NodeID,
			Logs:       s.collectLoadLogs(r.Context(), load, tail),
			ObservedAt: control.now(),
		}, http.StatusOK)
		return
	}
	approval, authorized, err := control.AuthorizePocketAction(
		load, placement, "logs", input.GrantID, input.ApprovalID,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	if !authorized {
		writeJSON(w, approval, http.StatusAccepted)
		return
	}
	result, err := s.fetchRemoteLoadLogs(
		r.Context(), control, placement, approval.ID, input.Tail,
	)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, result, http.StatusOK)
}

func (s *Server) fetchRemoteLoadLogs(
	ctx context.Context,
	control *ControlPlane,
	placement LoadPlacement,
	approvalID string,
	tail int,
) (RemoteLoadLogResult, error) {
	endpoints, err := control.ListEndpoints(placement.TargetNodeID)
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	endpointURL := ""
	for _, endpoint := range endpoints {
		if endpoint.Enabled && endpoint.Capability == "runtime.load.control" {
			endpointURL = strings.TrimRight(endpoint.URL, "/") + "/logs"
			break
		}
	}
	if endpointURL == "" {
		return RemoteLoadLogResult{}, errors.New("target host has no enabled runtime.load.control endpoint")
	}
	if tail <= 0 {
		tail = 200
	}
	if tail > 1000 {
		tail = 1000
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return RemoteLoadLogResult{}, errors.New("local node has no valid signing key")
	}
	input := RemoteLoadLogInput{
		SourceNodeID:      identity.NodeID,
		LoadID:            placement.LoadID,
		PlacementRevision: placement.Revision,
		ApprovalID:        approvalID,
		Tail:              tail,
		Nonce:             uuid.NewString(),
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadLogSigningPayload(input))),
	)
	payload, err := json.Marshal(input)
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(payload))
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := control.client.Do(request)
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return RemoteLoadLogResult{}, errors.New(strings.TrimSpace(string(body)))
	}
	var result RemoteLoadLogResult
	if err := json.Unmarshal(body, &result); err != nil {
		return RemoteLoadLogResult{}, err
	}
	return result, nil
}

func (s *Server) handleRemoteLoadLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input RemoteLoadLogInput
	if !decodeBody(w, r, &input) {
		return
	}
	if input.SourceNodeID == "" || input.LoadID == "" || input.PlacementRevision <= 0 ||
		input.ApprovalID == "" || input.Nonce == "" || input.Signature == "" {
		http.Error(w, "sourceNodeId, loadId, placementRevision, approvalId, nonce, and signature are required", http.StatusBadRequest)
		return
	}
	if input.Tail <= 0 || input.Tail > 1000 {
		http.Error(w, "tail must be between 1 and 1000", http.StatusBadRequest)
		return
	}
	source, entity, identity, err := s.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := verifyRemoteLoadLogSignature(source, input); err != nil {
		routingError(w, err)
		return
	}
	placement, err := control.GetLoadPlacement(input.LoadID)
	if err != nil {
		routingError(w, err)
		return
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID ||
		placement.Revision != input.PlacementRevision ||
		(input.LoadID != "" && input.LoadID != placement.LoadID) ||
		(input.PocketID != "" && input.PocketID != placement.PocketID) {
		http.Error(w, "remote load log request does not match the current local placement", http.StatusBadRequest)
		return
	}
	load, ok := s.store.GetRuntimeManifest(input.LoadID)
	if !ok {
		http.Error(w, "load not found", http.StatusNotFound)
		return
	}
	approval, err := control.GetLoadApproval(input.ApprovalID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := validateLoadApproval(approval, load, placement, "logs"); err != nil ||
		approval.Status != LoadApprovalApproved {
		http.Error(w, "load log access is not approved", http.StatusForbidden)
		return
	}
	_ = control.remoteLoadLogNonceRepository().PruneRemoteLoadLogNonces(control.now().Add(-24 * time.Hour))
	inserted, err := control.remoteLoadLogNonceRepository().RecordRemoteLoadLogNonce(packagekernel.RemoteLoadLogNonce{
		Nonce:        input.Nonce,
		SourceNodeID: source.NodeID,
		LoadID:       load.ID,
		CreatedAt:    control.now(),
	})
	if err != nil || !inserted {
		http.Error(w, "remote load log request was already used", http.StatusConflict)
		return
	}
	logs := s.collectLoadLogs(r.Context(), load, input.Tail)
	control.audit(entity.ID, "REMOTE_LOAD_LOGS_READ", load.ID, map[string]any{
		"sourceNodeId": source.NodeID,
		"approvalId":   approval.ID,
		"tail":         input.Tail,
	})
	writeJSON(w, RemoteLoadLogResult{
		LoadID:     placement.LoadID,
		PocketID:   placement.PocketID,
		NodeID:     identity.NodeID,
		Logs:       logs,
		ObservedAt: control.now(),
	}, http.StatusOK)
}

func (s *Server) validateRemoteLoadSource(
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
	if source.EntityID != entity.ID || !isMainPeer(source) ||
		(source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted) {
		return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, ErrNodeNotTrusted
	}
	if entity.CoordinatorNodeID != "" {
		if entity.CoordinatorNodeID != source.NodeID {
			return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, errors.New("remote load request must be signed by the entity coordinator")
		}
	} else if trustedHostCount(s.store.ListNodes(), entity.ID) > 1 {
		return NodeRecord{}, Entity{}, LocalNodeIdentityView{}, errors.New("entity coordinator is required before remote load requests can execute")
	}
	identity, err := s.store.LocalIdentity()
	return source, entity, identity, err
}

func verifyRemoteLoadLogSignature(source NodeRecord, input RemoteLoadLogInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("remote log source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(
		ed25519.PublicKey(publicKey),
		[]byte(remoteLoadLogSigningPayload(input)),
		signature,
	) {
		return errors.New("invalid remote load log signature")
	}
	return nil
}

func remoteLoadLogSigningPayload(input RemoteLoadLogInput) string {
	parts := []string{
		"xallet-remote-load-logs-v1",
		input.SourceNodeID,
		input.LoadID,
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

func (s *Server) collectLoadLogs(ctx context.Context, load Manifest, tail int) []string {
	state, _ := s.store.Get(load.ID)
	logs := append([]string(nil), state.Logs...)
	if len(logs) > tail {
		logs = logs[len(logs)-tail:]
	}
	if driver, err := s.supervisor.driverFor(load); err == nil && driver.Kind == DriverOCI {
		if output, err := s.supervisor.ociLogs(ctx, load.ID, tail); err == nil && strings.TrimSpace(output) != "" {
			logs = append(logs, output)
		}
	}
	return logs
}

func (s *Server) acceptRemoteLoadCommand(
	ctx context.Context,
	control *ControlPlane,
	input RemoteLoadCommandInput,
) (RemoteLoadCommandRecord, bool, error) {
	if input.SourceNodeID == "" || input.LoadID == "" || input.PlacementRevision <= 0 || input.Placement == nil ||
		input.IdempotencyKey == "" || input.Signature == "" {
		return RemoteLoadCommandRecord{}, false, errors.New("sourceNodeId, loadId, placementRevision, placement, idempotencyKey, and signature are required")
	}
	if _, err := uuid.Parse(input.LoadID); err != nil {
		return RemoteLoadCommandRecord{}, false, errors.New("loadId must be a UUID")
	}
	if input.DesiredStatus != StatusRunning && input.DesiredStatus != StatusStopped {
		return RemoteLoadCommandRecord{}, false, errors.New("desiredStatus must be running or stopped")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return RemoteLoadCommandRecord{}, false, err
	}
	source, ok := s.store.GetNode(input.SourceNodeID)
	if !ok {
		return RemoteLoadCommandRecord{}, false, ErrNodeNotFound
	}
	if source.EntityID != entity.ID || !isMainPeer(source) ||
		(source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted) {
		return RemoteLoadCommandRecord{}, false, ErrNodeNotTrusted
	}
	if entity.CoordinatorNodeID != "" {
		if entity.CoordinatorNodeID != source.NodeID {
			return RemoteLoadCommandRecord{}, false, errors.New("remote load command must be signed by the entity coordinator")
		}
	} else if trustedHostCount(s.store.ListNodes(), entity.ID) > 1 {
		return RemoteLoadCommandRecord{}, false, errors.New("entity coordinator is required before remote load commands can execute")
	}
	if err := verifyRemoteLoadCommandSignature(source, input); err != nil {
		return RemoteLoadCommandRecord{}, false, err
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return RemoteLoadCommandRecord{}, false, err
	}
	placement, err := remoteLoadCommandPlacement(input, entity.ID, identity.NodeID)
	if err != nil {
		return RemoteLoadCommandRecord{}, false, err
	}
	if existing, err := control.GetRemoteLoadCommand(input.IdempotencyKey); err == nil {
		if existing.SourceNodeID != input.SourceNodeID ||
			existing.LoadID != input.LoadID ||
			existing.PocketID != placement.PocketID ||
			existing.GuestComputerID != input.GuestComputerID ||
			existing.ServiceID != placement.ServiceID ||
			existing.PackageID != placement.PackageID ||
			string(existing.EngineID) != string(placement.EngineID) ||
			existing.PlacementRevision != input.PlacementRevision ||
			string(existing.DesiredStatus) != string(input.DesiredStatus) ||
			existing.ApprovalID != input.ApprovalID {
			return RemoteLoadCommandRecord{}, false, errors.New("idempotency key was already used for another command")
		}
		if existing.Status == "accepted" {
			if err := s.activateRemoteLoadCommand(ctx, control, &existing); err != nil {
				return RemoteLoadCommandRecord{}, false, err
			}
		}
		return existing, true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return RemoteLoadCommandRecord{}, false, err
	}
	if err := s.admitRemotePocketIntent(placement, input.PocketScoped, input.PocketIntent); err != nil {
		return RemoteLoadCommandRecord{}, false, err
	}

	if current, err := control.GetLoadPlacement(input.LoadID); err == nil {
		if current.Revision > placement.Revision {
			return RemoteLoadCommandRecord{}, false, errors.New("remote load command placement is older than the current local placement")
		}
		if current.Revision == placement.Revision && !sameRemoteLoadPlacement(current, placement) {
			return RemoteLoadCommandRecord{}, false, errors.New("remote load command does not match the current local placement")
		}
		if current.Revision < placement.Revision {
			if err := control.applyLoadPlacement(placement); err != nil {
				return RemoteLoadCommandRecord{}, false, err
			}
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		if err := control.applyLoadPlacement(placement); err != nil {
			return RemoteLoadCommandRecord{}, false, err
		}
	} else {
		return RemoteLoadCommandRecord{}, false, err
	}
	manifest, ok := s.catalog.GetByServiceID(placement.ServiceID)
	if !ok {
		return RemoteLoadCommandRecord{}, false, errors.New("target host does not have the service definition")
	}
	driver, err := s.supervisor.driverFor(manifest)
	if err != nil || !placementDriverSupported(driver) {
		return RemoteLoadCommandRecord{}, false, errors.New("target service definition is not a placeable execution Package")
	}
	if source.NodeID != identity.NodeID {
		approval, err := resolveRemoteLoadApproval(control, input)
		if err != nil {
			return RemoteLoadCommandRecord{}, false, err
		}
		if err := validateLoadApproval(
			approval, manifestWithID(manifest, placement.LoadID), placement,
			remoteLoadAction(input.DesiredStatus),
		); err != nil {
			return RemoteLoadCommandRecord{}, false, err
		}
		if approval.Status != LoadApprovalApproved {
			return RemoteLoadCommandRecord{}, false, errors.New("load approval is not approved")
		}
	}
	if isWorkerPlacementDriver(driver) {
		inventory, inventoryErr := control.GetHostRuntimeInventory(identity.NodeID)
		if inventoryErr != nil {
			return RemoteLoadCommandRecord{}, false, inventoryErr
		}
		pkg, reason := findWorkerPlacementPackage(inventory, driver)
		if pkg.ID == "" || pkg.ID != placement.PackageID {
			if reason == "" {
				reason = "placed Worker Package is not ready on the target host"
			}
			return RemoteLoadCommandRecord{}, false, errors.New(reason)
		}
	} else {
		inventories := s.supervisor.engineInventory(ctx)
		if !engineAvailable(inventories, placement.EngineID) {
			return RemoteLoadCommandRecord{}, false, errors.New("placed engine is not ready on the target host")
		}
	}

	now := time.Now().UTC()
	record := RemoteLoadCommandRecord{
		ID:                routingID("remote"),
		SourceNodeID:      source.NodeID,
		TargetNodeID:      identity.NodeID,
		LoadID:            placement.LoadID,
		PocketID:          placement.PocketID,
		GuestComputerID:   placement.GuestComputerID,
		ServiceID:         placement.ServiceID,
		PackageID:         placement.PackageID,
		EngineID:          string(placement.EngineID),
		PlacementRevision: placement.Revision,
		DesiredStatus:     string(input.DesiredStatus),
		ApprovalID:        input.ApprovalID,
		IdempotencyKey:    input.IdempotencyKey,
		Status:            "accepted",
		AcceptedAt:        now,
	}
	if err := control.SaveRemoteLoadCommand(record); err != nil {
		return RemoteLoadCommandRecord{}, false, err
	}
	control.audit(entity.ID, "REMOTE_LOAD_COMMAND_ACCEPTED", record.ID, map[string]any{
		"loadId":            record.LoadID,
		"pocketId":          record.PocketID,
		"guestComputerId":   record.GuestComputerID,
		"sourceNodeId":      record.SourceNodeID,
		"targetNodeId":      record.TargetNodeID,
		"placementRevision": record.PlacementRevision,
		"desiredStatus":     record.DesiredStatus,
		"approvalId":        record.ApprovalID,
	})
	if err := s.activateRemoteLoadCommand(ctx, control, &record); err != nil {
		return RemoteLoadCommandRecord{}, false, err
	}
	return record, false, nil
}

func (s *Server) activateRemoteLoadCommand(
	ctx context.Context,
	control *ControlPlane,
	record *RemoteLoadCommandRecord,
) error {
	placement, err := control.GetLoadPlacement(record.LoadID)
	if err != nil {
		return err
	}
	definition, ok := s.catalog.GetByServiceID(record.ServiceID)
	if !ok {
		return errors.New("target host does not have the service definition")
	}
	if materialized, found := s.store.GetRuntimeManifest(record.LoadID); found &&
		materialized.ServiceID == record.ServiceID {
		definition = materialized
	}
	load, err := runtimeManifestForPlacement(definition, placement, s.host)
	if err != nil {
		return err
	}
	if _, err := s.store.RegisterRuntimeManifest(load); err != nil {
		return err
	}
	if _, acquired, err := control.AcquireLoadLease(load.ID); err != nil {
		return err
	} else if !acquired {
		return errors.New("load execution lease is held by another host")
	}
	if driver, driverErr := s.supervisor.driverFor(load); driverErr == nil && isWorkerPlacementDriver(driver) && LoadStatus(record.DesiredStatus) == StatusRunning {
		approval, approvalErr := control.GetLoadApproval(record.ApprovalID)
		if approvalErr != nil {
			return approvalErr
		}
		identity, identityErr := s.store.LocalIdentity()
		if identityErr != nil {
			return identityErr
		}
		workerID := strings.TrimSpace(load.WorkerID)
		if workerID == "" {
			workerID = s.store.WorkerIDForLoad(load.ID)
		}
		authorizationRequest := packageprotocol.AuthorizationRequest{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: record.ID + ":apply",
			Action: pluginprotocol.OperationApply, Capability: workerPlacementCapability,
			PackageID: driver.Package, NodeID: identity.NodeID, WorkerID: workerID,
			PocketID: placement.PocketID, ItemID: load.ItemID, ApprovalID: approval.ID,
			CapabilityContext: append([]string(nil), load.Capabilities...),
		}
		authorization, authorizationErr := packagekernel.BuildAuthorizationContext(authorizationRequest, packageprotocol.AuthorizationDecisionRecord{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: authorizationRequest.RequestID,
			Decision: packageprotocol.AuthorizationApproved, GrantID: approval.GrantID,
			ApprovalID: approval.ID, Reason: "approved signed remote Worker activation",
		})
		if authorizationErr != nil {
			return authorizationErr
		}
		s.store.SetDesiredStatus(load.ID, StatusRunning)
		state, startErr := s.supervisor.startWorkerPackageWithAuthorization(ctx, load, driver, &authorization)
		if startErr != nil {
			return startErr
		}
		if state.Status != StatusRunning && state.Status != StatusStarting {
			return errors.New("remote Worker did not remain running after activation")
		}
		record.Status = "started"
		return control.UpdateRemoteLoadCommandStatus(record.ID, record.Status)
	}
	if _, err := s.supervisor.SetDesired(load, LoadStatus(record.DesiredStatus)); err != nil {
		return err
	}
	if state, ok := s.store.Get(load.ID); ok {
		_, _, _ = control.PublishLocalLoadObservation(state)
	}
	record.Status = "desired-recorded"
	return control.UpdateRemoteLoadCommandStatus(record.ID, record.Status)
}

func runtimeManifestForPlacement(
	definition Manifest,
	placement LoadPlacement,
	host HostKind,
) (Manifest, error) {
	target, ok := definition.Hosts[host]
	if !ok || !target.Enabled || target.Driver == nil || !placementDriverSupported(target.Driver) {
		return Manifest{}, errors.New("target service definition is not enabled for placement on this host")
	}
	driver := *target.Driver
	if driver.Kind == DriverOCI {
		driver.Engine = cloneEnginePlacement(target.Driver.Engine)
		driver.Engine.Pin = placement.EngineID
		driver.Engine.Prefer = nil
		driver.Engine.Avoid = nil
	} else if isWorkerPlacementDriver(&driver) {
		if placement.PackageID == "" || placement.PackageID != strings.TrimSpace(driver.Package) {
			return Manifest{}, errors.New("target Worker placement Package does not match the service definition")
		}
	} else {
		return Manifest{}, errors.New("target service definition does not have a supported placement driver")
	}
	target.Driver = &driver
	hosts := make(map[HostKind]HostTarget, len(definition.Hosts))
	for hostID, hostTarget := range definition.Hosts {
		hosts[hostID] = hostTarget
	}
	hosts[host] = target
	definition.ID = placement.LoadID
	definition.Hosts = hosts
	return definition, nil
}

func engineAvailable(inventories []EngineInventory, engineID EngineID) bool {
	for _, inventory := range inventories {
		if inventory.EngineID == engineID && engineReadyForPlacement(inventory) {
			return true
		}
	}
	return false
}

func trustedHostCount(nodes []NodeRecord, entityID string) int {
	count := 0
	for _, node := range nodes {
		if node.EntityID == entityID && isRuntimePeer(node) &&
			(node.TrustLevel == NodeTrustPaired || node.TrustLevel == NodeTrustTrusted) {
			count++
		}
	}
	return count
}

func verifyRemoteLoadCommandSignature(source NodeRecord, input RemoteLoadCommandInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("remote command source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(remoteLoadCommandSigningPayload(input)), signature) {
		return errors.New("invalid remote load command signature")
	}
	return nil
}

func remoteLoadCommandSigningPayload(input RemoteLoadCommandInput) string {
	placement, _ := json.Marshal(input.Placement)
	pocketIntent, _ := json.Marshal(input.PocketIntent)
	approval, _ := json.Marshal(input.Approval)
	parts := []string{
		"xallet-remote-load-v4",
		input.SourceNodeID,
		input.LoadID,
		input.GuestComputerID,
	}
	if input.LoadID != "" || input.PocketID != "" {
		parts = append(parts, input.LoadID, input.PocketID)
	}
	parts = append(parts,
		strconv.Itoa(input.PlacementRevision),
		string(input.DesiredStatus),
		input.ApprovalID,
		input.IdempotencyKey,
		string(placement),
		strconv.FormatBool(input.PocketScoped),
		string(pocketIntent),
		string(approval),
	)
	return strings.Join(parts, "\n")
}

func resolveRemoteLoadApproval(control *ControlPlane, input RemoteLoadCommandInput) (LoadApproval, error) {
	if input.ApprovalID == "" {
		return LoadApproval{}, errors.New("off-device remote load command requires approvalId")
	}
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
	approval = *input.Approval
	if err := control.applyLoadApproval(approval); err != nil {
		return LoadApproval{}, err
	}
	return approval, nil
}

func (s *Server) admitRemotePocketIntent(placement LoadPlacement, scoped bool, intent *PocketIntent) error {
	if !scoped {
		if intent != nil {
			return errors.New("remote load command includes Pocket intent without a Pocket Item placement")
		}
		return nil
	}
	if intent == nil || placement.PocketID == "" || intent.PocketID != placement.PocketID {
		return errors.New("remote load command Pocket intent does not match placement")
	}
	if _, err := s.store.ApplyReplicatedPocketIntent(*intent); err != nil {
		return fmt.Errorf("materialize remote Pocket intent: %w", err)
	}
	pocketID, item, found := s.store.loadPocketContext(placement.LoadID)
	if !found || pocketID != placement.PocketID {
		return errors.New("target host does not have the Pocket intent for the remote placement")
	}
	if item.Source != "" && item.Source != placement.ServiceID {
		return errors.New("remote load command service does not match its Pocket Item")
	}
	manifest, found := s.store.GetRuntimeManifest(placement.LoadID)
	if !found || manifest.ServiceID != placement.ServiceID {
		return errors.New("target Pocket Item did not materialize the placed service")
	}
	return nil
}

func remoteLoadCommandPlacement(input RemoteLoadCommandInput, entityID, targetNodeID string) (LoadPlacement, error) {
	if input.Placement == nil {
		return LoadPlacement{}, errors.New("remote load command placement is required")
	}
	placement := *input.Placement
	if placement.LoadID != input.LoadID || placement.PocketID != input.PocketID ||
		placement.GuestComputerID != input.GuestComputerID || placement.Revision != input.PlacementRevision ||
		placement.EntityID != entityID || placement.TargetNodeID != targetNodeID ||
		placement.ServiceID == "" || (placement.EngineID == "") == (placement.PackageID == "") || placement.Status != LoadPlacementPlanned {
		return LoadPlacement{}, errors.New("remote load command placement is not valid for this target")
	}
	return placement, nil
}

func sameRemoteLoadPlacement(left, right LoadPlacement) bool {
	return left.LoadID == right.LoadID && left.PocketID == right.PocketID &&
		left.ServiceID == right.ServiceID && left.EntityID == right.EntityID &&
		left.TargetNodeID == right.TargetNodeID && left.GuestComputerID == right.GuestComputerID &&
		left.PackageID == right.PackageID && left.EngineID == right.EngineID && left.Revision == right.Revision && left.Status == right.Status &&
		left.Reason == right.Reason
}

func remoteLoadIdempotencyKey(loadID, guestComputerID string, revision int, desired LoadStatus, approvalID string) string {
	return "remote-load:" + loadID + ":" + guestComputerID + ":" + strconv.Itoa(revision) + ":" + string(desired) + ":" + approvalID
}

func remoteLoadAction(desired LoadStatus) string {
	if desired == StatusStopped {
		return "stop"
	}
	return "start"
}

func manifestWithID(value Manifest, loadID string) Manifest {
	value.ID = loadID
	return value
}

func (c *ControlPlane) SaveRemoteLoadCommand(value RemoteLoadCommandRecord) error {
	return c.remoteLoadCommandRepository().PutRemoteLoadCommand(value)
}

func (c *ControlPlane) GetRemoteLoadCommand(idempotencyKey string) (RemoteLoadCommandRecord, error) {
	return c.remoteLoadCommandRepository().GetRemoteLoadCommand(idempotencyKey)
}

func (c *ControlPlane) UpdateRemoteLoadCommandStatus(id, status string) error {
	return c.remoteLoadCommandRepository().UpdateRemoteLoadCommandStatus(id, status)
}
