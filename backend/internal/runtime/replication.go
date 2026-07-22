package runtime

import (
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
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
	if !nodeHasRole(source, NodeRoleSync) {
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
		apply, versionErr := c.replicationWins(event)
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

func (c *ControlPlane) VerifyReplicationPull(nodeID, after, signatureValue string) error {
	node, ok := c.store.GetNode(nodeID)
	if !ok {
		return ErrNodeNotFound
	}
	entityID, err := c.entityID()
	if err != nil {
		return err
	}
	if node.EntityID != entityID || !nodeHasRole(node, NodeRoleSync) || (node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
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

func nodeHasRole(node NodeRecord, target NodeRole) bool {
	for _, role := range node.Roles {
		if role == target {
			return true
		}
	}
	return node.Role == target
}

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

func (c *ControlPlane) applyReplicationEvent(event ReplicationEvent) error {
	switch event.Kind {
	case "ENTITY_UPDATED":
		var value Entity
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO entities(id,display_name,status,created_at,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET display_name=excluded.display_name,status=excluded.status,updated_at=excluded.updated_at`, value.ID, value.DisplayName, value.Status, timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
	case "ACCOUNT_LINK_UPDATED":
		var value AccountLink
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO account_links(id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET label=excluded.label,status=excluded.status,metadata=excluded.metadata,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.AdapterID, value.Provider, value.ProviderAccountID, value.Label, value.Status, jsonText(value.Metadata), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
	case "ACCOUNT_BINDING_UPDATED":
		var value AccountBinding
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO account_bindings(id,entity_id,account_link_id,node_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET node_id=excluded.node_id,session_ref=excluded.session_ref,capabilities=excluded.capabilities,status=excluded.status,priority=excluded.priority,metadata=excluded.metadata,last_seen=excluded.last_seen,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.AccountLinkID, value.NodeID, value.SessionRef, jsonText(value.Capabilities), value.Status, value.Priority, jsonText(value.Metadata), timeText(value.LastSeen), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
	case "NODE_ENDPOINT_UPDATED":
		var value NodeEndpoint
		if err := json.Unmarshal(event.Body, &value); err != nil {
			return err
		}
		_, err := c.db.Exec(`INSERT INTO node_endpoints(id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET capability=excluded.capability,url=excluded.url,enabled=excluded.enabled,last_status_code=excluded.last_status_code,last_error=excluded.last_error,last_attempt_at=excluded.last_attempt_at,updated_at=excluded.updated_at`, value.ID, value.NodeID, value.Capability, value.URL, boolInt(value.Enabled), value.LastStatusCode, value.LastError, nullableTimeText(value.LastAttemptAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
		return err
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
		_, err := c.db.Exec(`INSERT INTO deliveries(id,entity_id,event_id,route_id,grant_id,target_capability,selected_node_id,endpoint_id,status,envelope,idempotency_key,attempt_count,next_attempt_at,last_status_code,last_error,approved_at,rejected_at,delivered_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET selected_node_id=excluded.selected_node_id,endpoint_id=excluded.endpoint_id,status=excluded.status,attempt_count=excluded.attempt_count,next_attempt_at=excluded.next_attempt_at,last_status_code=excluded.last_status_code,last_error=excluded.last_error,approved_at=excluded.approved_at,rejected_at=excluded.rejected_at,delivered_at=excluded.delivered_at,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.EventID, value.RouteID, value.GrantID, value.TargetCapability, value.SelectedNodeID, value.EndpointID, value.Status, value.Envelope, value.IdempotencyKey, value.AttemptCount, nullableTimeText(value.NextAttemptAt), value.LastStatusCode, value.LastError, nullableTimeText(value.ApprovedAt), nullableTimeText(value.RejectedAt), nullableTimeText(value.DeliveredAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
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
