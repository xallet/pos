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
)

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
		value, err = scanAccount(c.db.QueryRow(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links WHERE id=?`, resourceID))
	case "ACCOUNT_BINDING_UPDATED":
		if binding, ok := payload["binding"].(AccountBinding); ok {
			resourceID = binding.ID
			value = binding
		} else {
			raw, _ := json.Marshal(payload["binding"])
			var binding AccountBinding
			err = json.Unmarshal(raw, &binding)
			resourceID = binding.ID
			value = binding
		}
	case "NODE_ENDPOINT_UPDATED":
		resourceID = stringValue(payload["endpointId"])
		value, err = scanEndpoint(c.db.QueryRow(`SELECT id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at FROM node_endpoints WHERE id=?`, resourceID))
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
		value, err = scanGrant(c.db.QueryRow(`SELECT id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,created_at,updated_at FROM grants WHERE id=?`, resourceID))
	case "ROUTE_UPDATED":
		resourceID = stringValue(payload["routeId"])
		value, err = scanRoute(c.db.QueryRow(`SELECT id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at FROM routes WHERE id=?`, resourceID))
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
	_, _ = c.db.Exec(`INSERT OR IGNORE INTO replication_events(id,origin_node_id,entity_id,kind,resource_id,body,occurred_at) VALUES(?,?,?,?,?,?,?)`, id, identity.NodeID, entityID, kind, resourceID, body, timeText(now))
	_, _ = c.db.Exec(`INSERT INTO resource_versions(kind,resource_id,occurred_at,origin_node_id) VALUES(?,?,?,?) ON CONFLICT(kind,resource_id) DO UPDATE SET occurred_at=excluded.occurred_at,origin_node_id=excluded.origin_node_id`, kind, resourceID, timeText(now), identity.NodeID)
}

func (c *ControlPlane) ListReplicationEvents(after int64, limit int) ([]ReplicationEvent, int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := c.db.Query(`SELECT seq,id,origin_node_id,entity_id,kind,resource_id,body,occurred_at FROM replication_events WHERE seq>? ORDER BY seq LIMIT ?`, after, limit)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	out := []ReplicationEvent{}
	next := after
	for rows.Next() {
		var value ReplicationEvent
		var occurred string
		if err = rows.Scan(&value.Cursor, &value.ID, &value.OriginNodeID, &value.EntityID, &value.Kind, &value.ResourceID, &value.Body, &occurred); err != nil {
			return nil, next, err
		}
		value.OccurredAt = parseTime(occurred)
		next = value.Cursor
		out = append(out, value)
	}
	return out, next, rows.Err()
}

func (c *ControlPlane) ListReplicationPeers() ([]ReplicationPeerState, error) {
	rows, err := c.db.Query(`SELECT node_id,pull_cursor,push_cursor,last_error,last_sync_at FROM replication_peers ORDER BY node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReplicationPeerState{}
	for rows.Next() {
		var value ReplicationPeerState
		var lastSync sql.NullString
		if err = rows.Scan(&value.NodeID, &value.PullCursor, &value.PushCursor, &value.LastError, &lastSync); err != nil {
			return nil, err
		}
		value.LastSyncAt = parseNullableTime(lastSync)
		out = append(out, value)
	}
	return out, rows.Err()
}

func (c *ControlPlane) IngestReplication(input ReplicationBatchInput) (ReplicationBatchResult, error) {
	result := ReplicationBatchResult{Applied: []string{}, Duplicates: []string{}, Ignored: []string{}}
	source, ok := c.store.GetNode(input.SourceNodeID)
	if !ok {
		return result, ErrNodeNotFound
	}
	if source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted {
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
		insert, insertErr := c.db.Exec(`INSERT OR IGNORE INTO replication_events(id,origin_node_id,entity_id,kind,resource_id,body,occurred_at) VALUES(?,?,?,?,?,?,?)`, event.ID, event.OriginNodeID, event.EntityID, event.Kind, event.ResourceID, event.Body, timeText(event.OccurredAt))
		if insertErr != nil {
			return result, insertErr
		}
		affected, _ := insert.RowsAffected()
		if affected == 0 {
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
		_, err = c.db.Exec(`INSERT INTO resource_versions(kind,resource_id,occurred_at,origin_node_id) VALUES(?,?,?,?) ON CONFLICT(kind,resource_id) DO UPDATE SET occurred_at=excluded.occurred_at,origin_node_id=excluded.origin_node_id`, event.Kind, event.ResourceID, timeText(event.OccurredAt), event.OriginNodeID)
		if err != nil {
			return result, err
		}
		result.Applied = append(result.Applied, event.ID)
	}
	_ = c.db.QueryRow(`SELECT COALESCE(MAX(seq),0) FROM replication_events`).Scan(&result.NextCursor)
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
	if node.EntityID != entityID || !isSynchronizingPeer(node) || (node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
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
	return peer.NodeKind == NodeKindHost && peer.PeerRole == PeerRoleMain
}
func isRuntimePeer(peer NodeRecord) bool {
	return peer.NodeKind == NodeKindHost || peer.NodeKind == NodeKindGuest
}
func isSynchronizingPeer(peer NodeRecord) bool {
	return peer.PeerRole == PeerRoleMain || peer.PeerRole == PeerRoleSync
}
func isLinkPeer(peer NodeRecord) bool { return peer.PeerRole == PeerRoleLink }

func (c *ControlPlane) replicationWins(event ReplicationEvent) (bool, error) {
	var occurred, origin string
	err := c.db.QueryRow(`SELECT occurred_at,origin_node_id FROM resource_versions WHERE kind=? AND resource_id=?`, event.Kind, event.ResourceID).Scan(&occurred, &origin)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	incoming := timeText(event.OccurredAt)
	return incoming > occurred || (incoming == occurred && event.OriginNodeID > origin), nil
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
		return incoming.PlacementRevision > current.PlacementRevision, nil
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
		return incoming.Revision > current.Revision, nil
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
		return incoming.Revision > current.Revision, nil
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
		_, err := c.db.Exec(`INSERT INTO entities(id,display_name,coordinator_node_id,status,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET display_name=excluded.display_name,coordinator_node_id=excluded.coordinator_node_id,status=excluded.status,updated_at=excluded.updated_at`, value.ID, value.DisplayName, value.CoordinatorNodeID, value.Status, timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
	case "ACCOUNT_LINK_UPDATED":
		var value AccountLink
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO account_links(id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET label=excluded.label,status=excluded.status,metadata=excluded.metadata,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.AdapterID, value.Provider, value.ProviderAccountID, value.Label, value.Status, jsonText(value.Metadata), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		if err == nil && value.Status == AccountActive {
			c.reprocessQuarantine(value)
		}
		return err
	case "ACCOUNT_BINDING_UPDATED":
		var value AccountBinding
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO account_bindings(id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET node_id=excluded.node_id,adapter_id=excluded.adapter_id,provider_account_id=excluded.provider_account_id,session_ref=excluded.session_ref,capabilities=excluded.capabilities,status=excluded.status,priority=excluded.priority,metadata=excluded.metadata,last_seen=excluded.last_seen,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.AccountLinkID, value.NodeID, value.AdapterID, value.ProviderAccountID, value.SessionRef, jsonText(value.Capabilities), value.Status, value.Priority, jsonText(value.Metadata), timeText(value.LastSeen), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		if err == nil {
			if account, accountErr := scanAccount(c.db.QueryRow(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links WHERE id=?`, value.AccountLinkID)); accountErr == nil {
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
		_, err := c.store.upsertNodeLocked(NodeRecordInput{
			NodeID:       value.NodeID,
			EntityID:     value.EntityID,
			Placement:    value.Placement,
			Platform:     value.Platform,
			Capabilities: value.Capabilities,
			PublicKey:    value.PublicKey,
			TrustLevel:   value.TrustLevel,
			LastSeen:     value.LastSeen,
			SyncCursor:   value.SyncCursor,
		})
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
		_, err := c.db.Exec(`INSERT INTO node_endpoints(id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET capability=excluded.capability,url=excluded.url,enabled=excluded.enabled,last_status_code=excluded.last_status_code,last_error=excluded.last_error,last_attempt_at=excluded.last_attempt_at,updated_at=excluded.updated_at`, value.ID, value.NodeID, value.Capability, value.URL, boolInt(value.Enabled), value.LastStatusCode, value.LastError, nullableTimeText(value.LastAttemptAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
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
		_, err := c.db.Exec(`INSERT INTO grants(id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,account_link_id=excluded.account_link_id,event_types=excluded.event_types,allowed_fields=excluded.allowed_fields,approval=excluded.approval,enabled=excluded.enabled,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.Name, value.AccountLinkID, jsonText(value.EventTypes), jsonText(value.AllowedFields), value.Approval, boolInt(value.Enabled), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
	case "ROUTE_UPDATED":
		var value Route
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO routes(id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,event_type=excluded.event_type,grant_id=excluded.grant_id,target_capability=excluded.target_capability,target_placement=excluded.target_placement,preferred_node_id=excluded.preferred_node_id,enabled=excluded.enabled,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.Name, value.AccountLinkID, value.EventType, value.GrantID, value.TargetCapability, value.TargetPlacement, value.PreferredNodeID, boolInt(value.Enabled), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
	case "DELIVERY_STATUS_CHANGED":
		var value Delivery
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO deliveries(id,entity_id,event_id,content_id,route_id,grant_id,target_capability,selected_node_id,endpoint_id,status,envelope,idempotency_key,attempt_count,next_attempt_at,last_status_code,last_error,approved_at,rejected_at,delivered_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET selected_node_id=excluded.selected_node_id,endpoint_id=excluded.endpoint_id,status=excluded.status,attempt_count=excluded.attempt_count,next_attempt_at=excluded.next_attempt_at,last_status_code=excluded.last_status_code,last_error=excluded.last_error,approved_at=excluded.approved_at,rejected_at=excluded.rejected_at,delivered_at=excluded.delivered_at,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.EventID, value.ContentID, value.RouteID, value.GrantID, value.TargetCapability, value.SelectedNodeID, value.EndpointID, value.Status, value.Envelope, value.IdempotencyKey, value.AttemptCount, nullableTimeText(value.NextAttemptAt), value.LastStatusCode, value.LastError, nullableTimeText(value.ApprovedAt), nullableTimeText(value.RejectedAt), nullableTimeText(value.DeliveredAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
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
		_, err := c.db.Exec(`INSERT INTO execution_leases(action_key,account_link_id,holder_node_id,token,expires_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(action_key) DO UPDATE SET holder_node_id=excluded.holder_node_id,token=excluded.token,expires_at=excluded.expires_at,updated_at=excluded.updated_at`, event.ResourceID, stringValue(value["accountLinkId"]), stringValue(value["holderNodeId"]), stringValue(value["token"]), stringValue(value["expiresAt"]), timeText(event.OccurredAt))
		return err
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
		if node.NodeID == identity.NodeID || !isSynchronizingPeer(node) || (node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
			continue
		}
		endpoints, endpointErr := c.ListEndpoints(node.NodeID)
		if endpointErr != nil {
			continue
		}
		for _, endpoint := range endpoints {
			if endpoint.Enabled && endpoint.Capability == "sync.control" {
				if syncErr := c.syncReplicationPeer(ctx, node, endpoint); syncErr != nil {
					c.updateReplicationPeer(node.NodeID, syncErr.Error(), false)
				}
				break
			}
		}
	}
	return nil
}

func (c *ControlPlane) syncReplicationPeer(ctx context.Context, node NodeRecord, endpoint NodeEndpoint) error {
	var pullCursor, pushCursor int64
	err := c.db.QueryRow(`SELECT pull_cursor,push_cursor FROM replication_peers WHERE node_id=?`, node.NodeID).Scan(&pullCursor, &pushCursor)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = c.db.Exec(`INSERT INTO replication_peers(node_id) VALUES(?)`, node.NodeID)
		pullCursor, pushCursor = 0, 0
	}
	if err != nil {
		return err
	}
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
	_, err = c.db.Exec(`INSERT INTO replication_peers(node_id,pull_cursor,push_cursor,last_error,last_sync_at) VALUES(?,?,?,'',?) ON CONFLICT(node_id) DO UPDATE SET pull_cursor=excluded.pull_cursor,push_cursor=excluded.push_cursor,last_error='',last_sync_at=excluded.last_sync_at`, node.NodeID, pullCursor, pushCursor, timeText(c.now()))
	return err
}

func (c *ControlPlane) updateReplicationPeer(nodeID, message string, succeeded bool) {
	var lastSync any
	if succeeded {
		lastSync = timeText(c.now())
	}
	_, _ = c.db.Exec(`INSERT INTO replication_peers(node_id,last_error,last_sync_at) VALUES(?,?,?) ON CONFLICT(node_id) DO UPDATE SET last_error=excluded.last_error,last_sync_at=COALESCE(excluded.last_sync_at,replication_peers.last_sync_at)`, nodeID, message, lastSync)
}
