package kernel

import (
	"testing"
	"time"
)

func TestBuildObservationGrantPreservesEntityOwnershipAndDefaults(t *testing.T) {
	now := time.Date(2026, time.September, 25, 14, 0, 0, 0, time.UTC)
	value, err := BuildObservationGrant(ObservationGrantInput{PackageID: " xallet.io/observer ", NodeID: " node:one "}, "entity:one", "grant:one", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if value.PackageID != "xallet.io/observer" || value.NodeID != "node:one" || !value.Enabled || !value.AllowDetails {
		t.Fatalf("observation Grant was not normalized: %+v", value)
	}
	if _, err := BuildObservationGrant(ObservationGrantInput{ID: value.ID, PackageID: value.PackageID}, "entity:other", value.ID, &value, now); err == nil {
		t.Fatal("another Entity replaced the observation Grant")
	}
}

func TestDecideObservationAdmissionOwnsTrustAndGrantPolicy(t *testing.T) {
	base := ObservationAdmissionRequest{CompositionConfigured: true, PackageSelected: true, PackageTrust: PackageTrustTrusted, EntityID: "entity:one", PackageID: "xallet.io/observer", NodeID: "node:one"}
	tests := []struct {
		name     string
		mutate   func(*ObservationAdmissionRequest)
		detailed bool
		external bool
		wantErr  bool
	}{
		{name: "unconfigured development source", mutate: func(v *ObservationAdmissionRequest) { v.CompositionConfigured = false; v.PackageSelected = false }, detailed: true},
		{name: "unselected explicit source", mutate: func(v *ObservationAdmissionRequest) { v.PackageSelected = false }, external: true},
		{name: "untrusted source", mutate: func(v *ObservationAdmissionRequest) { v.PackageTrust = PackageTrustUntrusted }, external: true},
		{name: "local source", mutate: func(v *ObservationAdmissionRequest) { v.PackageTrust = PackageTrustLocal }, detailed: true},
		{name: "trusted observe mode", mutate: func(v *ObservationAdmissionRequest) { v.EntityID = "" }, detailed: true},
		{name: "trusted summary without grant"},
		{name: "trusted detailed grant", mutate: func(v *ObservationAdmissionRequest) {
			v.Grant = &ObservationGrant{EntityID: v.EntityID, PackageID: v.PackageID, NodeID: v.NodeID, Enabled: true, AllowDetails: true}
		}, detailed: true},
		{name: "wrong Node grant", mutate: func(v *ObservationAdmissionRequest) {
			v.Grant = &ObservationGrant{EntityID: v.EntityID, PackageID: v.PackageID, NodeID: "node:other", Enabled: true, AllowDetails: true}
		}},
		{name: "invalid trust", mutate: func(v *ObservationAdmissionRequest) { v.PackageTrust = "unknown" }, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := base
			if test.mutate != nil {
				test.mutate(&request)
			}
			decision, err := DecideObservationAdmission(request)
			if (err != nil) != test.wantErr {
				t.Fatalf("error=%v wantErr=%t", err, test.wantErr)
			}
			if decision.Detailed != test.detailed || decision.External != test.external {
				t.Fatalf("decision=%+v want detailed=%t external=%t", decision, test.detailed, test.external)
			}
		})
	}
}
