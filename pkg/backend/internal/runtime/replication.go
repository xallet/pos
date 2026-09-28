package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	packagekernel "github.com/xallet/xallet/kernel"
	"github.com/xallet/xallet/protocol/nodecontrol"
)

func (c *ControlPlane) replicationRepository() packagekernel.ReplicationStore {
	if c.replicationStore != nil {
		return c.replicationStore
	}
	return &sqliteReplicationStore{db: c.db}
}

func (c *ControlPlane) recordReplicationSnapshot(kind, entityID string, payload map[string]any) {
	var resourceID string
	var value any
	var err error
	switch kind {
	case "ENTITY_UPDATED":
		resourceID = entityID
		value, err = c.GetEntity()
	case "ACCOUNT_LINK_UPDATED":
		resourceID = stringValue(payload["accountLinkId"])
		value, err = c.identityRepository().GetAccountLink(resourceID)
	case "ACCOUNT_BINDING_UPDATED":
		resourceID = stringValue(payload["bindingId"])
		value, err = c.identityRepository().GetAccountBinding(resourceID)
	case "NODE_ENDPOINT_UPDATED":
		resourceID = stringValue(payload["endpointId"])
		value, err = c.nodeEndpointRepository().GetNodeEndpoint(resourceID)
	case "HOST_RUNTIME_INVENTORY_UPDATED":
		resourceID = stringValue(payload["nodeId"])
		value, err = c.GetHostRuntimeInventory(resourceID)
	case "LOAD_PLACEMENT_UPDATED":
		resourceID = stringValue(payload["loadId"])
		value, err = c.GetLoadPlacement(resourceID)
	case "POCKET_INTENT_UPDATED":
		resourceID = stringValue(payload["pocketId"])
		if pocket, ok := c.store.GetPocketRecord(resourceID); ok {
			value = pocketIntentFromRecord(pocket)
		} else {
			err = ErrPocketNotFound
		}
	case "ROUTE_LEASE_UPDATED":
		resourceID = stringValue(payload["routeLeaseId"])
		value, err = c.GetRouteLease(resourceID)
	case "LOAD_GRANT_UPDATED":
		resourceID = stringValue(payload["grantId"])
		value, err = c.GetLoadGrant(resourceID)
	case "LOAD_APPROVAL_UPDATED":
		resourceID = stringValue(payload["approvalId"])
		value, err = c.GetLoadApproval(resourceID)
	case "GRANT_UPDATED":
		resourceID = stringValue(payload["grantId"])
		value, err = c.authorizationRepository().GetGrant(resourceID)
	case "ROUTE_UPDATED":
		resourceID = stringValue(payload["routeId"])
		value, err = c.authorizationRepository().GetRoute(resourceID)
	case "DELIVERY_STATUS_CHANGED":
		resourceID = stringValue(payload["deliveryId"])
		value, err = c.GetDelivery(resourceID)
	default:
		return
	}
	if err == nil && resourceID != "" {
		c.recordReplicationValue(kind, resourceID, entityID, value)
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func (c *ControlPlane) recordReplicationValue(kind, resourceID, entityID string, value any) {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return
	}
	body, err := json.Marshal(value)
	if err != nil {
		return
	}
	now := c.now()
	id := routingID("rep")
	_, _ = c.replicationRepository().AppendReplicationEvent(ReplicationEvent{
		ID: id, OriginNodeID: identity.NodeID, EntityID: entityID, Kind: kind,
		ResourceID: resourceID, Body: body, OccurredAt: now,
	})
	_ = c.replicationRepository().PutResourceVersion(kind, resourceID, packagekernel.ReplicationVersion{OccurredAt: now, OriginNodeID: identity.NodeID})
}

func (c *ControlPlane) ListReplicationEvents(after int64, limit int) ([]ReplicationEvent, int64, error) {
	return c.replicationRepository().ListReplicationEvents(after, limit)
}

func (c *ControlPlane) ListReplicationPeers() ([]ReplicationPeerState, error) {
	return c.replicationRepository().ListReplicationPeers()
}

func (c *ControlPlane) IngestReplication(input ReplicationBatchInput) (ReplicationBatchResult, error) {
	result := ReplicationBatchResult{Applied: []string{}, Duplicates: []string{}, Ignored: []string{}}
	source, ok := c.store.GetNode(input.SourceNodeID)
	if !ok {
		return result, ErrNodeNotFound
	}
	if !isControlTrustedPeer(source) {
		return result, ErrNodeNotTrusted
	}
	entityID, err := c.entityID()
	if err != nil {
		return result, err
	}
	if source.EntityID != entityID {
		return result, errors.New("replication source belongs to another entity")
	}
	if !isSynchronizingPeer(source) {
		return result, errors.New("replication source does not have the sync role")
	}
	if err = verifyReplicationBatch(source, input); err != nil {
		return result, err
	}
	for _, event := range input.Events {
		if event.ID == "" || event.OriginNodeID == "" || event.ResourceID == "" || event.Kind == "" {
			return result, errors.New("invalid replication event")
		}
		if event.EntityID != entityID {
			return result, errors.New("replication event belongs to another entity")
		}
		inserted, insertErr := c.replicationRepository().AppendReplicationEvent(event)
		if insertErr != nil {
			return result, insertErr
		}
		if !inserted {
			result.Duplicates = append(result.Duplicates, event.ID)
			continue
		}
		apply, versionErr := c.replicationEventWins(event)
		if versionErr != nil {
			return result, versionErr
		}
		if !apply {
			result.Ignored = append(result.Ignored, event.ID)
			continue
		}
		if err = c.applyReplicationEvent(event); err != nil {
			return result, fmt.Errorf("apply replication event %s: %w", event.ID, err)
		}
		err = c.replicationRepository().PutResourceVersion(event.Kind, event.ResourceID, packagekernel.ReplicationVersion{OccurredAt: event.OccurredAt, OriginNodeID: event.OriginNodeID})
		if err != nil {
			return result, err
		}
		result.Applied = append(result.Applied, event.ID)
	}
	result.NextCursor, err = c.replicationRepository().NextReplicationCursor()
	if err != nil {
		return result, err
	}
	c.Wake()
	return result, nil
}

func verifyReplicationBatch(source NodeRecord, input ReplicationBatchInput) error {
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("replication source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil {
		return errors.New("invalid replication signature")
	}
	events, _ := json.Marshal(input.Events)
	digest := sha256.Sum256(events)
	payload := "xallet-replication-v1\n" + input.SourceNodeID + "\n" + base64.RawStdEncoding.EncodeToString(digest[:])
	if !ed25519.Verify(publicKey, []byte(payload), signature) {
		return errors.New("invalid replication signature")
	}
	return nil
}

func (c *ControlPlane) SignReplicationBatch(events []ReplicationEvent) (string, string, error) {
	identity, err := c.store.localIdentityForSigning()
	if err != nil {
		return "", "", err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		return "", "", err
	}
	eventsJSON, _ := json.Marshal(events)
	digest := sha256.Sum256(eventsJSON)
	payload := "xallet-replication-v1\n" + identity.NodeID + "\n" + base64.RawStdEncoding.EncodeToString(digest[:])
	signature := ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(payload))
	return identity.NodeID, base64.RawStdEncoding.EncodeToString(signature), nil
}

func (c *ControlPlane) SignReplicationPull(after string) (string, string, error) {
	identity, err := c.store.localIdentityForSigning()
	if err != nil {
		return "", "", err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		return "", "", err
	}
	payload := "xallet-replication-pull-v1\n" + identity.NodeID + "\n" + after
	signature := ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(payload))
	return identity.NodeID, base64.RawStdEncoding.EncodeToString(signature), nil
}

func (c *ControlPlane) VerifyReplicationPull(nodeID, after, signatureValue string) error {
	node, ok := c.store.GetNode(nodeID)
	if !ok {
		return ErrNodeNotFound
	}
	entityID, err := c.entityID()
	if err != nil {
		return err
	}
	if !isControlTrustedSynchronizingPeer(node, entityID) {
		return ErrNodeNotTrusted
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(node.PublicKey)
	if err != nil {
		return errors.New("replication source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(signatureValue)
	if err != nil || !ed25519.Verify(publicKey, []byte("xallet-replication-pull-v1\n"+nodeID+"\n"+after), signature) {
		return errors.New("invalid replication signature")
	}
	return nil
}

func isMainPeer(peer NodeRecord) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{Class: packagekernel.NodeAdmissionMain})
}
func isRuntimePeer(peer NodeRecord) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{Class: packagekernel.NodeAdmissionRuntime})
}
func isSynchronizingPeer(peer NodeRecord) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{Class: packagekernel.NodeAdmissionSynchronizing})
}
func isLinkPeer(peer NodeRecord) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{Class: packagekernel.NodeAdmissionLink})
}
func isControlTrustedPeer(peer NodeRecord) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{Trust: packagekernel.NodeTrustControl})
}
func isFullyTrustedPeer(peer NodeRecord) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{Trust: packagekernel.NodeTrustFull})
}
func isControlTrustedEntityPeer(peer NodeRecord, entityID string) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{EntityID: entityID, Trust: packagekernel.NodeTrustControl})
}
func isFullyTrustedEntityPeer(peer NodeRecord, entityID string) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{EntityID: entityID, Trust: packagekernel.NodeTrustFull})
}
func isControlTrustedRuntimePeer(peer NodeRecord, entityID string) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{EntityID: entityID, Class: packagekernel.NodeAdmissionRuntime, Trust: packagekernel.NodeTrustControl})
}
func isControlTrustedMainPeer(peer NodeRecord, entityID string) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{EntityID: entityID, Class: packagekernel.NodeAdmissionMain, Trust: packagekernel.NodeTrustControl})
}
func isControlTrustedSynchronizingPeer(peer NodeRecord, entityID string) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{EntityID: entityID, Class: packagekernel.NodeAdmissionSynchronizing, Trust: packagekernel.NodeTrustControl})
}
func isFullyTrustedRuntimePeer(peer NodeRecord, entityID string) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{EntityID: entityID, Class: packagekernel.NodeAdmissionRuntime, Trust: packagekernel.NodeTrustFull})
}
func isPairedRuntimePeer(peer NodeRecord) bool {
	return packagekernel.NodeAdmitted(peer, packagekernel.NodeAdmissionRequest{Class: packagekernel.NodeAdmissionRuntime, Trust: packagekernel.NodeTrustPairedOnly})
}

func (c *ControlPlane) replicationWins(event ReplicationEvent) (bool, error) {
	current, err := c.replicationRepository().GetResourceVersion(event.Kind, event.ResourceID)
	if err != nil {
		return false, err
	}
	return packagekernel.ReplicationEventWins(event, current), nil
}

// replicationEventWins adds resource-specific ordering where a timestamp is
// insufficient. Load placement revision is an explicit coordinator decision:
// a delayed revision must never move work back to a prior Computer.
func (c *ControlPlane) replicationEventWins(event ReplicationEvent) (bool, error) {
	switch event.Kind {
	case "LOAD_OBSERVATION_UPDATED":
		return c.loadObservationReplicationWins(event)
	case "ROUTE_LEASE_UPDATED":
		return c.routeLeaseReplicationWins(event)
	case "LOAD_PLACEMENT_UPDATED":
		return c.loadPlacementReplicationWins(event)
	default:
		return c.replicationWins(event)
	}
}

func (c *ControlPlane) loadObservationReplicationWins(event ReplicationEvent) (bool, error) {
	var incoming LoadObservation
	if err := json.Unmarshal(event.Body, &incoming); err != nil {
		return false, err
	}
	if incoming.LoadID == "" || incoming.NodeID == "" || event.ResourceID != loadObservationResourceID(incoming.LoadID, incoming.NodeID) {
		return false, errors.New("load observation replication resource does not match payload")
	}
	if err := validateReplicatedLoadObservation(incoming); err != nil {
		return false, err
	}
	current, err := c.GetLoadObservation(incoming.LoadID, incoming.NodeID)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if incoming.PlacementRevision != current.PlacementRevision {
		return packagekernel.ReplicationRevisionWins(incoming.PlacementRevision, &current.PlacementRevision), nil
	}
	return c.replicationWins(event)
}

func (c *ControlPlane) loadPlacementReplicationWins(event ReplicationEvent) (bool, error) {
	var incoming LoadPlacement
	if err := json.Unmarshal(event.Body, &incoming); err != nil {
		return false, err
	}
	if incoming.LoadID == "" || incoming.LoadID != event.ResourceID {
		return false, errors.New("load placement replication resource does not match payload")
	}
	current, err := c.GetLoadPlacement(incoming.LoadID)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if incoming.Revision != current.Revision {
		return packagekernel.ReplicationRevisionWins(incoming.Revision, &current.Revision), nil
	}
	// A placement revision is immutable. An identical replay is harmless, but
	// a same-revision conflict must not be resolved by arbitrary wall-clock
	// ordering from peers.
	return false, nil
}

func (c *ControlPlane) routeLeaseReplicationWins(event ReplicationEvent) (bool, error) {
	var incoming RouteLease
	if err := json.Unmarshal(event.Body, &incoming); err != nil {
		return false, err
	}
	if incoming.ID == "" || incoming.ID != event.ResourceID {
		return false, errors.New("route lease replication resource does not match payload")
	}
	current, err := c.GetRouteLease(incoming.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if incoming.Revision != current.Revision {
		return packagekernel.ReplicationRevisionWins(incoming.Revision, &current.Revision), nil
	}
	if incoming.PocketID != current.PocketID || incoming.RouteKey != current.RouteKey ||
		incoming.SourceNodeID != current.SourceNodeID || incoming.TargetNodeID != current.TargetNodeID {
		return false, nil
	}
	return c.replicationWins(event)
}

func (c *ControlPlane) applyReplicationEvent(event ReplicationEvent) error {
	switch event.Kind {
	case "ENTITY_UPDATED":
		var value Entity
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.identityRepository().PutEntity(value)
		return err
	case "ACCOUNT_LINK_UPDATED":
		var value AccountLink
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.identityRepository().PutAccountLink(value)
		if err == nil && value.Status == AccountActive {
			c.reprocessQuarantine(value)
		}
		return err
	case "ACCOUNT_BINDING_UPDATED":
		var value AccountBinding
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.identityRepository().PutAccountBinding(value)
		if err == nil {
			if account, accountErr := c.identityRepository().GetAccountLink(value.AccountLinkID); accountErr == nil {
				c.reprocessQuarantine(account)
			}
		}
		return err
	case "NODE_UPDATED":
		var value NodeRecord
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		c.store.mu.Lock()
		_, err := c.store.upsertNodeLocked(nodeRecordInput(value))
		if err == nil {
			err = c.store.persistLocked()
		}
		c.store.mu.Unlock()
		return err
	case "NODE_ENDPOINT_UPDATED":
		var value NodeEndpoint
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.nodeEndpointRepository().PutNodeEndpoint(value)
	case "HOST_RUNTIME_INVENTORY_UPDATED":
		var value HostRuntimeInventory
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		previous, previousErr := c.persistedComputerHealth(value.NodeID)
		err := c.applyHostRuntimeInventory(value)
		if err != nil || previousErr != nil {
			return err
		}
		current, currentErr := c.persistedComputerHealth(value.NodeID)
		if currentErr != nil {
			return currentErr
		}
		if entity, entityErr := c.GetEntity(); entityErr == nil {
			c.recordComputerHealthTransition(entity.ID, value.NodeID, previous, current)
		}
		return nil
	case "LOAD_PLACEMENT_UPDATED":
		var value LoadPlacement
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.applyLoadPlacement(value)
	case "POCKET_INTENT_UPDATED":
		var value PocketIntent
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.store.ApplyReplicatedPocketIntent(value)
		return err
	case "ROUTE_LEASE_UPDATED":
		var value RouteLease
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.applyRouteLease(value)
	case "LOAD_GRANT_UPDATED":
		var value LoadGrant
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.applyLoadGrant(value)
	case "LOAD_APPROVAL_UPDATED":
		var value LoadApproval
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.applyLoadApproval(value)
	case "LOAD_OBSERVATION_UPDATED":
		var value LoadObservation
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.applyReplicatedLoadObservation(value)
	case "LOAD_REPLICA_SET_UPDATED":
		var value LoadReplicaSet
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.applyLoadReplicaSet(value)
	case "ENTITY_INGRESS_UPDATED":
		var value EntityIngress
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.applyEntityIngress(value)
	case "GRANT_UPDATED":
		var value Grant
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.applyGrant(value)
		return err
	case "ROUTE_UPDATED":
		var value Route
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.authorizationRepository().PutRoute(value)
		return err
	case "DELIVERY_STATUS_CHANGED":
		var value Delivery
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.deliveryRepository().UpsertDelivery(value)
	case "CHANNEL_EVENT":
		var value ChannelEvent
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		return c.routeEvent(value, false)
	case "EXECUTION_LEASE_CLAIMED":
		var value map[string]any
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		expiresAt, err := time.Parse(time.RFC3339Nano, stringValue(value["expiresAt"]))
		if err != nil {
			return err
		}
		return c.executionLeaseRepository().PutExecutionLease(packagekernel.ExecutionLease{ActionKey: event.ResourceID, AccountLinkID: stringValue(value["accountLinkId"]), HolderNodeID: stringValue(value["holderNodeId"]), Token: stringValue(value["token"]), ExpiresAt: expiresAt, UpdatedAt: event.OccurredAt})
	default:
		return nil
	}
}

func parseReplicationCursor(value string) int64 {
	cursor, _ := strconv.ParseInt(value, 10, 64)
	return cursor
}

type replicationPeerResponse struct {
	SourceNodeID string             `json:"sourceNodeId"`
	Events       []ReplicationEvent `json:"events"`
	Signature    string             `json:"signature"`
	NextCursor   int64              `json:"nextCursor"`
}

// replicationPullInput is the transport-neutral admission input for a peer
// asking to read replication events. HTTP and Node-control RPC both delegate
// to this one trust, signature, and storage path.
type replicationPullInput struct {
	SourceNodeID string
	After        string
	Limit        int
	Signature    string
}

func (s *Server) acceptReplicationPull(control *ControlPlane, input replicationPullInput) (replicationPeerResponse, error) {
	if control == nil {
		return replicationPeerResponse{}, errors.New("replication routing is unavailable")
	}
	if strings.TrimSpace(input.SourceNodeID) == "" || strings.TrimSpace(input.Signature) == "" || input.Limit < 0 || input.Limit > 500 {
		return replicationPeerResponse{}, errors.New("invalid replication pull request")
	}
	if err := control.VerifyReplicationPull(input.SourceNodeID, input.After, input.Signature); err != nil {
		return replicationPeerResponse{}, err
	}
	events, next, err := control.ListReplicationEvents(parseReplicationCursor(input.After), input.Limit)
	if err != nil {
		return replicationPeerResponse{}, err
	}
	sourceNodeID, signature, err := control.SignReplicationBatch(events)
	if err != nil {
		return replicationPeerResponse{}, err
	}
	return replicationPeerResponse{SourceNodeID: sourceNodeID, Events: events, Signature: signature, NextCursor: next}, nil
}

func (s *Server) acceptReplicationPush(ctx context.Context, control *ControlPlane, input ReplicationBatchInput) (ReplicationBatchResult, error) {
	if control == nil {
		return ReplicationBatchResult{}, errors.New("replication routing is unavailable")
	}
	result, err := control.IngestReplication(input)
	if err != nil {
		return ReplicationBatchResult{}, err
	}
	if replicationAffectsPocketReconciliation(input.Events, result.Applied) && s != nil && s.supervisor != nil {
		s.supervisor.WakeReconciler()
	}
	return result, nil
}

func replicationEventToNodeControl(value ReplicationEvent) nodecontrol.ReplicationEvent {
	return nodecontrol.ReplicationEvent{
		ID:           value.ID,
		Cursor:       value.Cursor,
		OriginNodeID: value.OriginNodeID,
		EntityID:     value.EntityID,
		Kind:         value.Kind,
		ResourceID:   value.ResourceID,
		Body:         append([]byte(nil), value.Body...),
		OccurredAt:   value.OccurredAt,
	}
}

func replicationEventFromNodeControl(value nodecontrol.ReplicationEvent) ReplicationEvent {
	return ReplicationEvent{
		ID:           value.ID,
		Cursor:       value.Cursor,
		OriginNodeID: value.OriginNodeID,
		EntityID:     value.EntityID,
		Kind:         value.Kind,
		ResourceID:   value.ResourceID,
		Body:         append([]byte(nil), value.Body...),
		OccurredAt:   value.OccurredAt,
	}
}

func replicationEventsToNodeControl(values []ReplicationEvent) []nodecontrol.ReplicationEvent {
	result := make([]nodecontrol.ReplicationEvent, 0, len(values))
	for _, value := range values {
		result = append(result, replicationEventToNodeControl(value))
	}
	return result
}

func replicationEventsFromNodeControl(values []nodecontrol.ReplicationEvent) []ReplicationEvent {
	result := make([]ReplicationEvent, 0, len(values))
	for _, value := range values {
		result = append(result, replicationEventFromNodeControl(value))
	}
	return result
}

func replicationPullResponseToNodeControl(value replicationPeerResponse) nodecontrol.ReplicationPullResponse {
	return nodecontrol.ReplicationPullResponse{
		SourceNodeID: value.SourceNodeID,
		Events:       replicationEventsToNodeControl(value.Events),
		Signature:    value.Signature,
		NextCursor:   value.NextCursor,
	}
}

func replicationPullResponseFromNodeControl(value nodecontrol.ReplicationPullResponse) replicationPeerResponse {
	return replicationPeerResponse{
		SourceNodeID: value.SourceNodeID,
		Events:       replicationEventsFromNodeControl(value.Events),
		Signature:    value.Signature,
		NextCursor:   value.NextCursor,
	}
}

func replicationPushRequestToNodeControl(value ReplicationBatchInput) nodecontrol.ReplicationPushRequest {
	return nodecontrol.ReplicationPushRequest{
		SourceNodeID: value.SourceNodeID,
		Events:       replicationEventsToNodeControl(value.Events),
		Signature:    value.Signature,
	}
}

func replicationPushRequestFromNodeControl(value nodecontrol.ReplicationPushRequest) ReplicationBatchInput {
	return ReplicationBatchInput{
		SourceNodeID: value.SourceNodeID,
		Events:       replicationEventsFromNodeControl(value.Events),
		Signature:    value.Signature,
	}
}

func replicationPushResponseToNodeControl(value ReplicationBatchResult) nodecontrol.ReplicationPushResponse {
	return nodecontrol.ReplicationPushResponse{
		Applied:    append([]string(nil), value.Applied...),
		Duplicates: append([]string(nil), value.Duplicates...),
		Ignored:    append([]string(nil), value.Ignored...),
		NextCursor: value.NextCursor,
	}
}

func (c *ControlPlane) replicationWorker() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
		}
		_ = c.syncReplicationPeers(context.Background())
	}
}

func (c *ControlPlane) syncReplicationPeers(ctx context.Context) error {
	nodes := c.store.ListNodes()
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	for _, node := range nodes {
		if node.NodeID == identity.NodeID || !isSynchronizingPeer(node) || !isControlTrustedPeer(node) {
			continue
		}
		if syncErr := c.syncReplicationPeer(ctx, node); syncErr != nil {
			c.updateReplicationPeer(node.NodeID, syncErr.Error(), false)
		}
	}
	return nil
}

// syncReplicationPeer uses a published Node-control endpoint first. Once a
// Node has selected that transport, any malformed or rejected connection is a
// failure rather than a reason to send the same control request over HTTP.
// The signed HTTP route is retained only for Nodes that have not yet published
// their Node-control endpoint during the development migration.
func (c *ControlPlane) syncReplicationPeer(ctx context.Context, node NodeRecord) error {
	peer, err := c.replicationRepository().EnsureReplicationPeer(node.NodeID)
	if err != nil {
		return err
	}
	if used, rpcErr := c.syncReplicationPeerNodeControl(ctx, node, &peer); used {
		return rpcErr
	}
	endpoints, err := c.ListEndpoints(node.NodeID)
	if err != nil {
		return err
	}
	for _, endpoint := range endpoints {
		if endpoint.Enabled && endpoint.Capability == "sync.control" {
			return c.syncReplicationPeerHTTP(ctx, node, endpoint, &peer)
		}
	}
	return nil
}

func (c *ControlPlane) syncReplicationPeerNodeControl(ctx context.Context, node NodeRecord, peer *ReplicationPeerState) (bool, error) {
	if peer == nil {
		return true, errors.New("replication peer state is required")
	}
	after := strconv.FormatInt(peer.PullCursor, 10)
	localNodeID, pullSignature, err := c.SignReplicationPull(after)
	if err != nil {
		return true, err
	}
	pullRequest := nodecontrol.ReplicationPullRequest{
		SourceNodeID: localNodeID,
		After:        after,
		Limit:        200,
		Signature:    pullSignature,
	}
	var pulledWire nodecontrol.ReplicationPullResponse
	used, err := c.callNodeControl(
		ctx, node.NodeID, nodecontrol.OperationReplicationPull,
		"replication-pull:"+node.NodeID+":"+after,
		pullRequest, &pulledWire,
	)
	if !used || err != nil {
		return used, err
	}
	if pulledWire.SourceNodeID != node.NodeID {
		return true, errors.New("replication response Node mismatch")
	}
	pulled := replicationPullResponseFromNodeControl(pulledWire)
	if len(pulled.Events) > 0 {
		if _, err = c.IngestReplication(ReplicationBatchInput{
			SourceNodeID: pulled.SourceNodeID,
			Events:       pulled.Events,
			Signature:    pulled.Signature,
		}); err != nil {
			return true, err
		}
		peer.PullCursor = pulled.NextCursor
	}
	events, next, err := c.ListReplicationEvents(peer.PushCursor, 200)
	if err != nil {
		return true, err
	}
	if len(events) > 0 {
		sourceNodeID, signature, signErr := c.SignReplicationBatch(events)
		if signErr != nil {
			return true, signErr
		}
		pushRequest := replicationPushRequestToNodeControl(ReplicationBatchInput{
			SourceNodeID: sourceNodeID,
			Events:       events,
			Signature:    signature,
		})
		var pushedWire nodecontrol.ReplicationPushResponse
		pushUsed, pushErr := c.callNodeControl(
			ctx, node.NodeID, nodecontrol.OperationReplicationPush,
			fmt.Sprintf("replication-push:%s:%d:%d", node.NodeID, peer.PushCursor, next),
			pushRequest, &pushedWire,
		)
		if !pushUsed {
			return true, errors.New("Node-control endpoint disappeared during replication sync")
		}
		if pushErr != nil {
			return true, pushErr
		}
		peer.PushCursor = next
	}
	return true, c.saveReplicationPeerSuccess(peer)
}

func (c *ControlPlane) syncReplicationPeerHTTP(ctx context.Context, node NodeRecord, endpoint NodeEndpoint, peer *ReplicationPeerState) error {
	if peer == nil {
		return errors.New("replication peer state is required")
	}
	pullCursor, pushCursor := peer.PullCursor, peer.PushCursor
	baseURL, err := url.Parse(endpoint.URL)
	if err != nil {
		return err
	}
	after := strconv.FormatInt(pullCursor, 10)
	localNodeID, pullSignature, err := c.SignReplicationPull(after)
	if err != nil {
		return err
	}
	query := baseURL.Query()
	query.Set("nodeId", localNodeID)
	query.Set("after", after)
	query.Set("limit", "200")
	baseURL.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL.String(), nil)
	if err != nil {
		return err
	}
	request.Header.Set("X-Xallet-Signature", pullSignature)
	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	pullBody, _ := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("replication pull failed: %s", strings.TrimSpace(string(pullBody)))
	}
	var pulled replicationPeerResponse
	if err = json.Unmarshal(pullBody, &pulled); err != nil {
		return err
	}
	if len(pulled.Events) > 0 {
		if pulled.SourceNodeID != node.NodeID {
			return errors.New("replication response node mismatch")
		}
		if _, err = c.IngestReplication(ReplicationBatchInput{SourceNodeID: pulled.SourceNodeID, Events: pulled.Events, Signature: pulled.Signature}); err != nil {
			return err
		}
		pullCursor = pulled.NextCursor
	}
	events, next, err := c.ListReplicationEvents(pushCursor, 200)
	if err != nil {
		return err
	}
	if len(events) > 0 {
		sourceNodeID, signature, signErr := c.SignReplicationBatch(events)
		if signErr != nil {
			return signErr
		}
		payload, _ := json.Marshal(ReplicationBatchInput{SourceNodeID: sourceNodeID, Events: events, Signature: signature})
		pushRequest, requestErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(payload))
		if requestErr != nil {
			return requestErr
		}
		pushRequest.Header.Set("Content-Type", "application/json")
		pushResponse, responseErr := c.client.Do(pushRequest)
		if responseErr != nil {
			return responseErr
		}
		pushBody, _ := io.ReadAll(io.LimitReader(pushResponse.Body, 1<<20))
		pushResponse.Body.Close()
		if pushResponse.StatusCode < 200 || pushResponse.StatusCode >= 300 {
			return fmt.Errorf("replication push failed: %s", strings.TrimSpace(string(pushBody)))
		}
		pushCursor = next
	}
	peer.PullCursor = pullCursor
	peer.PushCursor = pushCursor
	return c.saveReplicationPeerSuccess(peer)
}

func (c *ControlPlane) saveReplicationPeerSuccess(peer *ReplicationPeerState) error {
	if peer == nil {
		return errors.New("replication peer state is required")
	}
	peer.LastError = ""
	now := c.now()
	peer.LastSyncAt = &now
	return c.replicationRepository().SaveReplicationPeer(*peer)
}

func (c *ControlPlane) updateReplicationPeer(nodeID, message string, succeeded bool) {
	var lastSync *time.Time
	if succeeded {
		now := c.now()
		lastSync = &now
	}
	_ = c.replicationRepository().UpdateReplicationPeerError(nodeID, message, lastSync)
}
