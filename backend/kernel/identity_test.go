package kernel

import (
	"encoding/json"
	"testing"
	"time"
)

func TestIdentityAndAuthorizationRecordsAreNeutralKernelTypes(t *testing.T) {
	now := time.Unix(100, 0).UTC()
	entity := Entity{ID: "entity-1", DisplayName: "Personal", Status: EntityActive, CreatedAt: now, UpdatedAt: now}
	profile := Profile{ID: "profile-1", EntityID: entity.ID, DisplayName: "Owner", Status: "active", CreatedAt: now, UpdatedAt: now}
	identity := ProfileIdentity{ID: "identity-1", EntityID: entity.ID, Kind: ProfileIdentityPerson, Label: "Owner", Status: "active", CreatedAt: now, UpdatedAt: now}
	grant := Grant{ID: "grant-1", EntityID: entity.ID, AccountLinkID: "account-1", Approval: ApprovalEveryTime, Enabled: true, CreatedAt: now, UpdatedAt: now}
	audit := AuditEntry{ID: "audit-1", EntityID: entity.ID, Kind: "worker.started", ResourceID: "worker-1", OccurredAt: now}

	payload, err := json.Marshal(struct {
		Entity   Entity
		Profile  Profile
		Identity ProfileIdentity
		Grant    Grant
		Audit    AuditEntry
	}{entity, profile, identity, grant, audit})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) == 0 {
		t.Fatal("kernel records must serialize")
	}
	if grant.Approval != ApprovalEveryTime || audit.EntityID != entity.ID {
		t.Fatalf("unexpected neutral records: grant=%+v audit=%+v", grant, audit)
	}
}

func TestKernelApprovalRecordsKeepProviderDetailsOutOfShape(t *testing.T) {
	approval := LoadApproval{
		ID: "approval-1", EntityID: "entity-1", GrantID: "grant-1", LoadID: "load-1",
		Action: "worker.apply", Status: LoadApprovalApproved,
		RequestedByNodeID: "node-a", ApprovedByNodeID: "node-b",
	}
	if approval.Status != LoadApprovalApproved || approval.Action != "worker.apply" {
		t.Fatalf("unexpected approval record: %+v", approval)
	}
}
