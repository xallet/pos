package kernel

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type collectingAuditStore struct {
	entries []AuditEntry
	err     error
}

func (store *collectingAuditStore) ListAuditEntries(string, int) ([]AuditEntry, error) {
	return append([]AuditEntry(nil), store.entries...), store.err
}

func (store *collectingAuditStore) AppendAuditEntry(entry AuditEntry) error {
	if store.err != nil {
		return store.err
	}
	store.entries = append(store.entries, entry)
	return nil
}

func TestAuditServiceSelectsAndProjectsNeutralDetails(t *testing.T) {
	store := &collectingAuditStore{}
	service, err := NewAuditService(store)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.September, 25, 14, 0, 0, 0, time.FixedZone("test", 2*60*60))
	details := map[string]any{
		"targetNodeId":  "node-2",
		"status":        ResolutionResolved,
		"secret":        "must-not-persist",
		"payload":       map[string]any{"text": "private content"},
		"remoteAddress": "192.0.2.10:5000",
		"path":          "/private/path",
		"resolution": ResolutionTrail{
			Request: CapabilityResolutionRequest{Capability: "worker.apply", PackageID: "worker-package"},
			Status:  ResolutionResolved, SelectedPackageID: "worker-package", SelectedNodeID: "node-2",
			Steps: []ResolutionStep{{Kind: ResolutionStepPackage, ID: "worker-package", Outcome: "selected", Message: "private adapter message"}},
		},
	}
	entry, selected, err := service.Record(AuditEntry{
		ID: "audit-1", EntityID: "entity-1", Kind: "LOAD_PLACEMENT_RESOLVED",
		ResourceID: "load-1", Details: details, OccurredAt: now,
	})
	if err != nil || !selected {
		t.Fatalf("record selected audit: selected=%t err=%v", selected, err)
	}
	if len(store.entries) != 1 || store.entries[0].ID != entry.ID || !entry.OccurredAt.Equal(now.UTC()) || entry.OccurredAt.Location() != time.UTC {
		t.Fatalf("unexpected stored audit entry: %+v", store.entries)
	}
	for _, forbidden := range []string{"secret", "payload", "remoteAddress", "path"} {
		if _, found := entry.Details[forbidden]; found {
			t.Fatalf("audit projection retained %s: %#v", forbidden, entry.Details)
		}
	}
	resolution, ok := entry.Details["resolution"].(map[string]any)
	if !ok || resolution["selectedPackageId"] != "worker-package" || resolution["selectedNodeId"] != "node-2" || resolution["status"] != string(ResolutionResolved) {
		t.Fatalf("safe resolution projection was not retained: %#v", entry.Details["resolution"])
	}
	steps, ok := resolution["steps"].([]any)
	if !ok || len(steps) != 1 {
		t.Fatalf("safe resolution steps were not retained: %#v", resolution)
	}
	step, ok := steps[0].(map[string]any)
	if !ok {
		t.Fatalf("invalid projected resolution step: %#v", steps[0])
	}
	if _, leaked := step["message"]; leaked {
		t.Fatalf("resolution message leaked into audit: %#v", step)
	}
	if details["secret"] != "must-not-persist" {
		t.Fatal("audit projection mutated the caller's detail map")
	}
}

func TestAuditServiceRejectsUnselectedAndMalformedCandidates(t *testing.T) {
	store := &collectingAuditStore{}
	service, err := NewAuditService(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, selected, err := service.Record(AuditEntry{ID: "audit-1", Kind: "PROVIDER_PAYLOAD_CAPTURED", OccurredAt: time.Now()}); err != nil || selected {
		t.Fatalf("unknown provider event was selected: selected=%t err=%v", selected, err)
	}
	if len(store.entries) != 0 {
		t.Fatalf("unselected event reached the store: %+v", store.entries)
	}
	if _, selected, err := service.Record(AuditEntry{Kind: "ENTITY_UPDATED", OccurredAt: time.Now()}); err == nil || !selected {
		t.Fatalf("malformed selected event was not rejected: selected=%t err=%v", selected, err)
	}
	if len(store.entries) != 0 {
		t.Fatalf("malformed event reached the store: %+v", store.entries)
	}
}

func TestAuditServiceOmitsOversizedDetailsAndPropagatesStoreFailure(t *testing.T) {
	store := &collectingAuditStore{}
	service, _ := NewAuditService(store)
	entry, selected, err := service.Record(AuditEntry{
		ID: "audit-large", Kind: "WORKER_EVENT", ResourceID: "event-1", OccurredAt: time.Now(),
		Details: map[string]any{"status": strings.Repeat("x", maxAuditScalarLength+1)},
	})
	if err != nil || !selected || entry.Details != nil {
		t.Fatalf("oversized details were not safely omitted: selected=%t entry=%+v err=%v", selected, entry, err)
	}
	store.err = errors.New("store failed")
	if _, selected, err := service.Record(AuditEntry{ID: "audit-2", Kind: "ENTITY_UPDATED", OccurredAt: time.Now()}); !selected || !errors.Is(err, store.err) {
		t.Fatalf("store failure was not propagated: selected=%t err=%v", selected, err)
	}
}

func TestKernelSelectsEveryDynamicRuntimeAuditKind(t *testing.T) {
	kinds := []string{
		"DELIVERY_APPROVE", "DELIVERY_REJECT", "DELIVERY_RETRY",
		"APPLICATION_VOLUME_SNAPSHOT_HANDOFF_IMPORTED", "APPLICATION_VOLUME_SNAPSHOT_HANDOFF_RESTORED",
		"WORKER_EXECUTION_ADMITTED", "WORKER_EXECUTION_BLOCKED", "WORKER_EXECUTION_PENDING",
		"ORGANIZER_EXECUTION_ADMITTED", "ORGANIZER_EXECUTION_BLOCKED", "ORGANIZER_EXECUTION_PENDING",
		"MANAGER_ACTIVATION_EXECUTION_ADMITTED", "MANAGER_ACTIVATION_EXECUTION_BLOCKED", "MANAGER_ACTIVATION_EXECUTION_PENDING",
		"APPLICATION_GATEWAY_CONNECTION_ACCEPTED", "APPLICATION_GATEWAY_CONNECTION_FORWARDED",
		"APPLICATION_GATEWAY_CONNECTION_REJECTED", "APPLICATION_GATEWAY_UPSTREAM_DENIED", "APPLICATION_GATEWAY_UPSTREAM_UNAVAILABLE",
		"APPLICATION_VOLUME_RELEASED", "APPLICATION_VOLUME_RELEASE_FAILED",
		"DRIVE_MOUNTED", "DRIVE_UNMOUNTED", "PACKAGE_STARTED", "PACKAGE_STOPPED",
	}
	for _, kind := range kinds {
		if !AuditKindSelected(kind) {
			t.Errorf("dynamic runtime audit kind %s is not selected", kind)
		}
	}
}
