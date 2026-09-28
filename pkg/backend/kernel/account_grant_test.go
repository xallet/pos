package kernel

import (
	"strings"
	"testing"
	"time"
)

func TestBuildAccountGrantOwnsValidationAndNormalization(t *testing.T) {
	now := time.Date(2026, time.September, 25, 14, 0, 0, 0, time.UTC)
	account := AccountLink{ID: "account:one", EntityID: "entity:one", Status: AccountActive}
	value, err := BuildAccountGrant(GrantInput{
		Name: " Read events ", AccountLinkID: " account:one ",
		EventTypes:    []string{"message", " message ", ""},
		AllowedFields: []string{"text", " payload.safe ", "text"},
	}, "entity:one", "grant:one", account, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if value.Name != "Read events" || value.AccountLinkID != account.ID ||
		strings.Join(value.EventTypes, ",") != "message" ||
		strings.Join(value.AllowedFields, ",") != "payload.safe,text" ||
		value.Approval != ApprovalEveryTime || !value.Enabled {
		t.Fatalf("account Grant was not normalized: %+v", value)
	}
	account.Status = AccountDisabled
	if _, err := BuildAccountGrant(GrantInput{
		Name: "Read", AccountLinkID: account.ID, EventTypes: []string{"message"}, AllowedFields: []string{"text"},
	}, "entity:one", "grant:two", account, nil, now); err == nil {
		t.Fatal("disabled account link was accepted")
	}
}

func TestAccountGrantRevocationIsTerminalAcrossReplication(t *testing.T) {
	now := time.Date(2026, time.September, 25, 14, 0, 0, 0, time.UTC)
	value := Grant{ID: "grant:one", EntityID: "entity:one", Enabled: true, CreatedAt: now, UpdatedAt: now}
	revoked, status, err := ChangeAccountGrantStatus(value, "entity:one", false, true, now.Add(time.Minute))
	if err != nil || status != "revoked" || revoked.Enabled || revoked.RevokedAt == nil {
		t.Fatalf("Grant was not revoked terminally: value=%+v status=%s err=%v", revoked, status, err)
	}
	if _, _, err := ChangeAccountGrantStatus(revoked, "entity:one", true, false, now.Add(2*time.Minute)); err == nil {
		t.Fatal("revoked Grant was re-enabled")
	}
	if merged, persist := MergeAccountGrant(&revoked, value); persist || merged.RevokedAt == nil {
		t.Fatalf("stale Grant replaced terminal revocation: %+v persist=%v", merged, persist)
	}
}

func TestBuildEventRouteBindsActiveGrantAndPreservesCreation(t *testing.T) {
	now := time.Date(2026, time.September, 25, 14, 0, 0, 0, time.UTC)
	grant := Grant{ID: "grant:one", EntityID: "entity:one", AccountLinkID: "account:one", Enabled: true}
	value, err := BuildEventRoute(RouteInput{
		Name: " Messages ", AccountLinkID: " account:one ", GrantID: " grant:one ",
		TargetCapability: " message.receive ", TargetPlacement: NodePlacementDevice,
	}, "entity:one", "route:one", grant, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if value.Name != "Messages" || value.TargetCapability != "message.receive" || !value.Enabled {
		t.Fatalf("event Route was not normalized: %+v", value)
	}
	updated, err := BuildEventRoute(RouteInput{
		ID: value.ID, Name: value.Name, AccountLinkID: value.AccountLinkID,
		GrantID: value.GrantID, TargetCapability: value.TargetCapability,
	}, "entity:one", value.ID, grant, &value, now.Add(time.Minute))
	if err != nil || !updated.CreatedAt.Equal(now) {
		t.Fatalf("event Route creation time changed: value=%+v err=%v", updated, err)
	}
	grant.Enabled = false
	if _, err := BuildEventRoute(RouteInput{
		Name: "Messages", AccountLinkID: grant.AccountLinkID, GrantID: grant.ID, TargetCapability: "message.receive",
	}, "entity:one", "route:two", grant, nil, now); err == nil {
		t.Fatal("disabled Grant was accepted by a Route")
	}
}
