package protocol

import "testing"

func TestPackageRelationshipKindsAreCanonical(t *testing.T) {
	for _, kind := range PackageRelationshipKinds() {
		if err := (PackageRelationship{Kind: kind, Target: "package:target"}).Validate(); err != nil {
			t.Fatalf("relationship %q rejected: %v", kind, err)
		}
	}
}

func TestPackageRelationshipRejectsUnknownOrUnsafeTargets(t *testing.T) {
	tests := []PackageRelationship{
		{Kind: "coordinates", Target: "package:target"},
		{Kind: RelationshipUses},
		{Kind: RelationshipUses, Target: "package:target\nprivate"},
	}
	for _, relationship := range tests {
		if err := relationship.Validate(); err == nil {
			t.Fatalf("invalid relationship accepted: %+v", relationship)
		}
	}
}
