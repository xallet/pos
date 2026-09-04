package runtime

import (
	"strings"
	"testing"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

func TestStandingPermissionLifecycleIsDurableAndRevocationIsTerminal(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-permission", DisplayName: "Permission Test"}); err != nil {
		t.Fatal(err)
	}
	account, err := control.UpsertAccount(AccountLinkInput{AdapterID: "test", Provider: "test", ProviderAccountID: "account", Label: "Test", Status: AccountActive})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := control.UpsertGrant(GrantInput{Name: "Read events", AccountLinkID: account.ID, EventTypes: []string{"event"}, AllowedFields: []string{"text"}, Approval: ApprovalEveryTime})
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	facade := serverInterfaceFacade{server: server}
	disabledInput := false
	if _, err := server.v1UpdatePermission(control, "grant:"+grant.ID, v1PermissionInput{Enabled: &disabledInput}); err == nil || !strings.Contains(err.Error(), "permission action") {
		t.Fatalf("PATCH must not bypass durable permission actions, err=%v", err)
	}
	op, err := facade.V1PermissionAction("grant:"+grant.ID, httpinterface.V1ActionInput{Action: "disable"})
	if err != nil {
		t.Fatalf("disable permission: %v", err)
	}
	waitForPermissionOperation(t, control, op.ID, OperationCompleted)
	disabled, err := control.authorizationRepository().GetGrant(grant.ID)
	if err != nil || disabled.Enabled || disabled.RevokedAt != nil {
		t.Fatalf("permission was not durably disabled: value=%+v err=%v", disabled, err)
	}

	value, err := applyV1PermissionAction(control, "grant:"+grant.ID, "enable")
	if err != nil || value.Status != "active" {
		t.Fatalf("enable permission: value=%+v err=%v", value, err)
	}
	value, err = applyV1PermissionAction(control, "grant:"+grant.ID, "revoke")
	if err != nil || value.Status != "revoked" {
		t.Fatalf("revoke permission: value=%+v err=%v", value, err)
	}
	revoked, err := control.authorizationRepository().GetGrant(grant.ID)
	if err != nil || revoked.Enabled || revoked.RevokedAt == nil {
		t.Fatalf("permission revocation was not persisted: value=%+v err=%v", revoked, err)
	}
	if _, err := applyV1PermissionAction(control, "grant:"+grant.ID, "enable"); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("revoked permission must not be re-enabled, err=%v", err)
	}
	if _, err := control.UpsertGrant(GrantInput{ID: grant.ID, Name: grant.Name, AccountLinkID: account.ID, EventTypes: grant.EventTypes, AllowedFields: grant.AllowedFields, Approval: grant.Approval}); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("PATCH-style update must not replace a revoked permission, err=%v", err)
	}
	stale := revoked
	stale.Enabled = true
	stale.RevokedAt = nil
	stale.UpdatedAt = stale.UpdatedAt.Add(time.Minute)
	if applied, err := control.applyGrant(stale); err != nil || applied.RevokedAt == nil || applied.Enabled {
		t.Fatalf("replicated state must not resurrect a revoked permission: value=%+v err=%v", applied, err)
	}
}

func TestPocketPermissionUsesTheSameLifecycle(t *testing.T) {
	_, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-pocket-permission", DisplayName: "Pocket Permission Test"}); err != nil {
		t.Fatal(err)
	}
	grant, err := control.UpsertPocketGrant(PocketGrantInput{Name: "Run service", ServiceID: "test.service", Actions: []string{"start"}, Approval: ApprovalEveryTime})
	if err != nil {
		t.Fatal(err)
	}
	value, err := applyV1PermissionAction(control, "pocket-grant:"+grant.ID, "disable")
	if err != nil || value.Status != "disabled" {
		t.Fatalf("disable Pocket permission: value=%+v err=%v", value, err)
	}
	value, err = applyV1PermissionAction(control, "pocket-grant:"+grant.ID, "revoke")
	if err != nil || value.Status != "revoked" {
		t.Fatalf("revoke Pocket permission: value=%+v err=%v", value, err)
	}
	persisted, err := control.GetLoadGrant(grant.ID)
	if err != nil || persisted.Enabled || persisted.RevokedAt == nil {
		t.Fatalf("Pocket permission revocation was not persisted: value=%+v err=%v", persisted, err)
	}
	if _, err := applyV1PermissionAction(control, "pocket-grant:"+grant.ID, "enable"); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("revoked Pocket permission must not be re-enabled, err=%v", err)
	}
	stale := persisted
	stale.Enabled = true
	stale.RevokedAt = nil
	stale.UpdatedAt = stale.UpdatedAt.Add(time.Minute)
	if err := control.applyLoadGrant(stale); err != nil {
		t.Fatal(err)
	}
	persisted, err = control.GetLoadGrant(grant.ID)
	if err != nil || persisted.RevokedAt == nil || persisted.Enabled {
		t.Fatalf("replicated state must not resurrect a revoked Pocket permission: value=%+v err=%v", persisted, err)
	}
}

func waitForPermissionOperation(t *testing.T, control *ControlPlane, id string, want OperationStatus) Operation {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		value, err := control.GetOperation(id)
		if err != nil {
			t.Fatal(err)
		}
		if value.Status == want {
			return value
		}
		if value.Status == OperationFailed {
			t.Fatalf("permission operation failed: %+v", value)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("permission operation %s did not reach %s", id, want)
	return Operation{}
}
