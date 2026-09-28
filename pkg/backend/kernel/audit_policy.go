package kernel

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"time"
	"unicode"
)

const (
	maxAuditIdentityLength = 512
	maxAuditScalarLength   = 512
	maxAuditListLength     = 64
	maxAuditDetailsBytes   = 16 << 10
)

// AuditService is the kernel gate in front of durable audit storage. Runtime
// adapters may submit transition candidates, but only kernel-selected kinds
// and the kernel's privacy-safe detail projection are persisted.
type AuditService struct {
	store AuditStore
}

func NewAuditService(store AuditStore) (*AuditService, error) {
	if store == nil {
		return nil, errors.New("audit service requires a store")
	}
	return &AuditService{store: store}, nil
}

// Record selects and normalizes one audit candidate before persistence. The
// selected result is false for an event that is not part of the kernel audit
// policy; unselected events are deliberately not written.
func (service *AuditService) Record(candidate AuditEntry) (entry AuditEntry, selected bool, err error) {
	if service == nil || service.store == nil {
		return AuditEntry{}, false, errors.New("audit service is unavailable")
	}
	entry, selected, err = PlanAuditEntry(candidate)
	if err != nil || !selected {
		return entry, selected, err
	}
	if err := service.store.AppendAuditEntry(entry); err != nil {
		return AuditEntry{}, true, err
	}
	return entry, true, nil
}

// PlanAuditEntry is the pure audit-selection policy. It rejects malformed
// selected events and removes host-private, provider-native, and arbitrary
// payload fields from otherwise valid candidates.
func PlanAuditEntry(candidate AuditEntry) (AuditEntry, bool, error) {
	candidate.Kind = strings.TrimSpace(candidate.Kind)
	if _, selected := selectedAuditKinds[candidate.Kind]; !selected {
		return AuditEntry{}, false, nil
	}
	candidate.ID = strings.TrimSpace(candidate.ID)
	candidate.EntityID = strings.TrimSpace(candidate.EntityID)
	candidate.ResourceID = strings.TrimSpace(candidate.ResourceID)
	if !validAuditIdentity(candidate.ID, false) {
		return AuditEntry{}, true, errors.New("audit entry id is invalid")
	}
	if !validAuditIdentity(candidate.EntityID, true) {
		return AuditEntry{}, true, errors.New("audit Entity id is invalid")
	}
	if !validAuditIdentity(candidate.ResourceID, true) {
		return AuditEntry{}, true, errors.New("audit resource id is invalid")
	}
	if candidate.OccurredAt.IsZero() {
		return AuditEntry{}, true, errors.New("audit occurrence time is required")
	}
	candidate.OccurredAt = candidate.OccurredAt.UTC()
	candidate.Details = projectAuditDetails(candidate.Details)
	return candidate, true, nil
}

// AuditKindSelected reports whether the kernel records a transition kind. It
// is useful to validate dynamic runtime event families before they are wired.
func AuditKindSelected(kind string) bool {
	_, selected := selectedAuditKinds[strings.TrimSpace(kind)]
	return selected
}

// selectedAuditKinds is intentionally closed. Adding a runtime transition does
// not automatically make its provider data durable; its neutral audit meaning
// must first be admitted here.
var selectedAuditKinds = map[string]struct{}{
	"ACCOUNT_BINDING_UPDATED":                       {},
	"ACCOUNT_LINK_UPDATED":                          {},
	"APPLICATION_GATEWAY_CONNECTION_ACCEPTED":       {},
	"APPLICATION_GATEWAY_CONNECTION_FORWARDED":      {},
	"APPLICATION_GATEWAY_CONNECTION_REJECTED":       {},
	"APPLICATION_GATEWAY_UPSTREAM_DENIED":           {},
	"APPLICATION_GATEWAY_UPSTREAM_UNAVAILABLE":      {},
	"APPLICATION_VOLUME_ATTACHED":                   {},
	"APPLICATION_VOLUME_DELETED":                    {},
	"APPLICATION_VOLUME_DETACHED":                   {},
	"APPLICATION_VOLUME_PREPARED":                   {},
	"APPLICATION_VOLUME_RELEASED":                   {},
	"APPLICATION_VOLUME_RELEASE_FAILED":             {},
	"APPLICATION_VOLUME_SNAPSHOT_EXPORTED":          {},
	"APPLICATION_VOLUME_SNAPSHOT_HANDOFF_CANCELLED": {},
	"APPLICATION_VOLUME_SNAPSHOT_HANDOFF_EXPIRED":   {},
	"APPLICATION_VOLUME_SNAPSHOT_HANDOFF_IMPORTED":  {},
	"APPLICATION_VOLUME_SNAPSHOT_HANDOFF_RECEIVED":  {},
	"APPLICATION_VOLUME_SNAPSHOT_HANDOFF_REQUESTED": {},
	"APPLICATION_VOLUME_SNAPSHOT_HANDOFF_RESTORED":  {},
	"APPLICATION_VOLUME_SNAPSHOT_IMPORTED":          {},
	"APPLICATION_VOLUME_SNAPSHOT_RESTORED":          {},
	"COMPUTER_GUEST_ADMITTED":                       {},
	"COMPUTER_GUEST_BOUND":                          {},
	"COMPUTER_GUEST_INVENTORY_ADMITTED":             {},
	"COMPUTER_GUEST_OBSERVED":                       {},
	"COMPUTER_HEALTH_CHANGED":                       {},
	"COMPUTER_REGISTRATION_DEFERRED":                {},
	"DELIVERY_APPROVE":                              {},
	"DELIVERY_ATTEMPT_FAILED":                       {},
	"DELIVERY_CREATED":                              {},
	"DELIVERY_DELIVERED":                            {},
	"DELIVERY_REJECT":                               {},
	"DELIVERY_RETRY":                                {},
	"DELIVERY_WAITING_TARGET":                       {},
	"DISPLAY_AUDIO_AUTHORIZED":                      {},
	"DISPLAY_AUDIO_STOPPED":                         {},
	"DISPLAY_SURFACE_ACCESS":                        {},
	"DRIVE_MOUNTED":                                 {},
	"DRIVE_UNMOUNTED":                               {},
	"ENTITY_INGRESS_UPDATED":                        {},
	"ENTITY_RECOVERED":                              {},
	"ENTITY_UPDATED":                                {},
	"EXECUTION_LEASE_CLAIMED":                       {},
	"GRANT_STATUS_UPDATED":                          {},
	"GRANT_UPDATED":                                 {},
	"HOST_CAPABILITY_ALLOWED":                       {},
	"HOST_CAPABILITY_DENIED":                        {},
	"HOST_RUNTIME_INVENTORY_UPDATED":                {},
	"HOST_RUNTIME_OCI_RESOURCES_OBSERVED":           {},
	"IDENTITY_PASSKEY_ADDED":                        {},
	"IDENTITY_PASSKEY_AUTHENTICATED":                {},
	"LINK_BINDING_APPROVED":                         {},
	"LINK_BINDING_REJECTED":                         {},
	"LINK_BINDING_RELEASED":                         {},
	"LINK_BINDING_RESOLVED":                         {},
	"LINK_BINDING_SELECTED":                         {},
	"LINK_COMMAND_COMPLETED":                        {},
	"LINK_COMMAND_QUEUED":                           {},
	"LINK_CONTEXT_AVAILABLE":                        {},
	"LINK_CONTEXT_STALE":                            {},
	"LOAD_APPROVAL_DECIDED":                         {},
	"LOAD_APPROVAL_REQUESTED":                       {},
	"LOAD_FAILOVER_PLANNED":                         {},
	"LOAD_FAILOVER_RESTORE_BLOCKED":                 {},
	"LOAD_FAILOVER_RESTORE_DISPATCHED":              {},
	"LOAD_GRANT_STATUS_UPDATED":                     {},
	"LOAD_GRANT_UPDATED":                            {},
	"LOAD_OBSERVATION_CHANGED":                      {},
	"LOAD_PLACEMENT_RESOLVED":                       {},
	"LOAD_PLACEMENT_UPDATED":                        {},
	"LOAD_REPLICA_RETIRED":                          {},
	"LOAD_REPLICA_SET_UPDATED":                      {},
	"MANAGER_ACTIVATION_EXECUTION_ADMITTED":         {},
	"MANAGER_ACTIVATION_EXECUTION_BLOCKED":          {},
	"MANAGER_ACTIVATION_EXECUTION_PENDING":          {},
	"NODE_ENDPOINT_UPDATED":                         {},
	"OBSERVATION_GRANT_UPDATED":                     {},
	"OPERATION_CREATED":                             {},
	"OPERATION_INTERRUPTED":                         {},
	"ORGANIZER_EXECUTION_ADMITTED":                  {},
	"ORGANIZER_EXECUTION_BLOCKED":                   {},
	"ORGANIZER_EXECUTION_PENDING":                   {},
	"PACKAGE_STARTED":                               {},
	"PACKAGE_STOPPED":                               {},
	"PEER_GATEWAY_REQUEST_ACCEPTED":                 {},
	"POCKET_INTENT_UPDATED":                         {},
	"POCKET_ORGANIZER_COMMANDS_EXECUTED":            {},
	"PROFILE_ESTABLISHED":                           {},
	"REMOTE_LOAD_COMMAND_ACCEPTED":                  {},
	"REMOTE_LOAD_EXECUTED":                          {},
	"REMOTE_LOAD_LOGS_READ":                         {},
	"ROUTE_LEASE_RELEASED":                          {},
	"ROUTE_LEASE_UPDATED":                           {},
	"ROUTE_UPDATED":                                 {},
	"RUNTIME_COMPOSITION_UPDATED":                   {},
	"WORKER_EVENT":                                  {},
	"WORKER_EXECUTION_ADMITTED":                     {},
	"WORKER_EXECUTION_BLOCKED":                      {},
	"WORKER_EXECUTION_PENDING":                      {},
	"WORKER_HANDOFF_CANCELLED":                      {},
	"WORKER_HANDOFF_COMMITTED":                      {},
	"WORKER_HANDOFF_PREPARED":                       {},
	"WORKER_HANDOFF_REQUESTED":                      {},
}

type auditDetailShape uint8

const (
	auditDetailScalar auditDetailShape = iota
	auditDetailStringList
	auditDetailResolution
)

// auditDetailShapes is a conservative neutral projection. Notably absent are
// request/response bodies, messages, errors, reasons, native paths, network
// addresses, provider remotes, commands, credentials, and arbitrary payloads.
var auditDetailShapes = map[string]auditDetailShape{
	"access":                    auditDetailScalar,
	"accountLinkId":             auditDetailScalar,
	"action":                    auditDetailScalar,
	"adapter":                   auditDetailScalar,
	"allowed":                   auditDetailScalar,
	"applicationId":             auditDetailScalar,
	"approvalId":                auditDetailScalar,
	"argumentCount":             auditDetailScalar,
	"attempt":                   auditDetailScalar,
	"builderPackageId":          auditDetailScalar,
	"builders":                  auditDetailStringList,
	"capability":                auditDetailScalar,
	"code":                      auditDetailScalar,
	"commandDigest":             auditDetailScalar,
	"commandId":                 auditDetailScalar,
	"commandIds":                auditDetailStringList,
	"computerNodeId":            auditDetailScalar,
	"contextId":                 auditDetailScalar,
	"coordinatorNodeId":         auditDetailScalar,
	"deleted":                   auditDetailScalar,
	"desiredStatus":             auditDetailScalar,
	"diskId":                    auditDetailScalar,
	"driveId":                   auditDetailScalar,
	"enabled":                   auditDetailScalar,
	"endpoint":                  auditDetailScalar,
	"engineCount":               auditDetailScalar,
	"engineId":                  auditDetailScalar,
	"expiresAt":                 auditDetailScalar,
	"externalContainerCount":    auditDetailScalar,
	"externalNetworkCount":      auditDetailScalar,
	"externalVolumeCount":       auditDetailScalar,
	"grantId":                   auditDetailScalar,
	"guestComputerId":           auditDetailScalar,
	"handoffId":                 auditDetailScalar,
	"health":                    auditDetailScalar,
	"holderNodeId":              auditDetailScalar,
	"identityId":                auditDetailScalar,
	"instanceCount":             auditDetailScalar,
	"itemCount":                 auditDetailScalar,
	"itemId":                    auditDetailScalar,
	"kind":                      auditDetailScalar,
	"lifecycle":                 auditDetailScalar,
	"linkNodeId":                auditDetailScalar,
	"loadId":                    auditDetailScalar,
	"managedContainerCount":     auditDetailScalar,
	"managedNetworkCount":       auditDetailScalar,
	"managedVolumeCount":        auditDetailScalar,
	"managerPackageIds":         auditDetailStringList,
	"manifestId":                auditDetailScalar,
	"method":                    auditDetailScalar,
	"microphone":                auditDetailScalar,
	"microphoneGrantId":         auditDetailScalar,
	"mode":                      auditDetailScalar,
	"nodeId":                    auditDetailScalar,
	"occurredAt":                auditDetailScalar,
	"operation":                 auditDetailScalar,
	"organizerPackageId":        auditDetailScalar,
	"ownership":                 auditDetailScalar,
	"packageId":                 auditDetailScalar,
	"parentLoadId":              auditDetailScalar,
	"passkeyId":                 auditDetailScalar,
	"placementReady":            auditDetailScalar,
	"placementRevision":         auditDetailScalar,
	"playback":                  auditDetailScalar,
	"playbackGrantId":           auditDetailScalar,
	"pocketId":                  auditDetailScalar,
	"previousBuilderPackageId":  auditDetailScalar,
	"previousDesiredStatus":     auditDetailScalar,
	"previousHealth":            auditDetailScalar,
	"previousInstanceCount":     auditDetailScalar,
	"previousNodeId":            auditDetailScalar,
	"previousPlacementReady":    auditDetailScalar,
	"previousPlacementRevision": auditDetailScalar,
	"previousStatus":            auditDetailScalar,
	"receivedAt":                auditDetailScalar,
	"receiverNodeId":            auditDetailScalar,
	"replica":                   auditDetailScalar,
	"replicas":                  auditDetailScalar,
	"resolution":                auditDetailResolution,
	"resourcePressureKnown":     auditDetailScalar,
	"retryable":                 auditDetailScalar,
	"revision":                  auditDetailScalar,
	"routeId":                   auditDetailScalar,
	"routeKey":                  auditDetailScalar,
	"schema":                    auditDetailScalar,
	"scope":                     auditDetailScalar,
	"serviceId":                 auditDetailScalar,
	"sha256":                    auditDetailScalar,
	"sizeBytes":                 auditDetailScalar,
	"snapshotId":                auditDetailScalar,
	"sourceNodeId":              auditDetailScalar,
	"status":                    auditDetailScalar,
	"statusCode":                auditDetailScalar,
	"success":                   auditDetailScalar,
	"systemCapture":             auditDetailScalar,
	"systemCaptureGrantId":      auditDetailScalar,
	"tail":                      auditDetailScalar,
	"targetCapability":          auditDetailScalar,
	"targetComputerNodeId":      auditDetailScalar,
	"targetLoadId":              auditDetailScalar,
	"targetNodeId":              auditDetailScalar,
	"tls":                       auditDetailScalar,
	"type":                      auditDetailScalar,
	"virtualizerLoadId":         auditDetailScalar,
	"visibility":                auditDetailScalar,
	"workerCount":               auditDetailScalar,
	"workerId":                  auditDetailScalar,
}

func projectAuditDetails(details map[string]any) map[string]any {
	if len(details) == 0 {
		return nil
	}
	projected := make(map[string]any, len(details))
	for key, value := range details {
		shape, allowed := auditDetailShapes[key]
		if !allowed {
			continue
		}
		var safe any
		var ok bool
		switch shape {
		case auditDetailScalar:
			safe, ok = projectBoundedScalar(value)
		case auditDetailStringList:
			safe, ok = projectBoundedStringList(value)
		case auditDetailResolution:
			safe, ok = projectAuditResolution(value)
		}
		if ok {
			projected[key] = safe
		}
	}
	if len(projected) == 0 {
		return nil
	}
	payload, err := json.Marshal(projected)
	if err != nil || len(payload) > maxAuditDetailsBytes {
		return nil
	}
	return projected
}

func projectBoundedScalar(value any) (any, bool) {
	if value == nil {
		return nil, false
	}
	if timestamp, ok := value.(time.Time); ok {
		if timestamp.IsZero() {
			return nil, false
		}
		return timestamp.UTC().Format(time.RFC3339Nano), true
	}
	if number, ok := value.(json.Number); ok {
		if integer, err := number.Int64(); err == nil {
			return integer, true
		}
		decimal, err := number.Float64()
		return decimal, err == nil && !math.IsInf(decimal, 0) && !math.IsNaN(decimal)
	}
	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return nil, false
		}
		reflected = reflected.Elem()
	}
	if !reflected.IsValid() {
		return nil, false
	}
	switch reflected.Kind() {
	case reflect.String:
		text := reflected.String()
		if len(text) > maxAuditScalarLength || strings.IndexFunc(text, unicode.IsControl) >= 0 {
			return nil, false
		}
		return text, true
	case reflect.Bool:
		return reflected.Bool(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflected.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return reflected.Uint(), true
	case reflect.Float32, reflect.Float64:
		value := reflected.Float()
		return value, !math.IsInf(value, 0) && !math.IsNaN(value)
	default:
		return nil, false
	}
}

func projectBoundedStringList(value any) (any, bool) {
	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return nil, false
		}
		reflected = reflected.Elem()
	}
	if !reflected.IsValid() || (reflected.Kind() != reflect.Slice && reflected.Kind() != reflect.Array) || reflected.Len() > maxAuditListLength {
		return nil, false
	}
	items := make([]string, 0, reflected.Len())
	for index := 0; index < reflected.Len(); index++ {
		item, ok := projectBoundedScalar(reflected.Index(index).Interface())
		if !ok {
			return nil, false
		}
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		items = append(items, text)
	}
	return items, true
}

func projectAuditResolution(value any) (any, bool) {
	payload, err := json.Marshal(value)
	if err != nil || len(payload) > maxAuditDetailsBytes {
		return nil, false
	}
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, false
	}
	return projectResolutionValue(decoded, 0)
}

var resolutionDetailKeys = map[string]struct{}{
	"capability": {}, "id": {}, "kind": {}, "nodeId": {}, "outcome": {},
	"packageId": {}, "request": {}, "role": {}, "selectedNodeId": {},
	"selectedPackageId": {}, "status": {}, "steps": {},
}

func projectResolutionValue(value any, depth int) (any, bool) {
	if depth > 4 {
		return nil, false
	}
	switch typed := value.(type) {
	case map[string]any:
		projected := make(map[string]any, len(typed))
		for key, nested := range typed {
			if _, allowed := resolutionDetailKeys[key]; !allowed {
				continue
			}
			safe, ok := projectResolutionValue(nested, depth+1)
			if ok {
				projected[key] = safe
			}
		}
		return projected, len(projected) > 0
	case []any:
		if len(typed) > maxAuditListLength {
			return nil, false
		}
		projected := make([]any, 0, len(typed))
		for _, nested := range typed {
			safe, ok := projectResolutionValue(nested, depth+1)
			if !ok {
				continue
			}
			projected = append(projected, safe)
		}
		return projected, true
	default:
		return projectBoundedScalar(typed)
	}
}

func validAuditIdentity(value string, allowEmpty bool) bool {
	if value == "" {
		return allowEmpty
	}
	return len(value) <= maxAuditIdentityLength && strings.IndexFunc(value, unicode.IsControl) < 0
}
