package runtime

import "testing"

func TestValidatePocketVolumeSpecsSeparatesSnapshotAndExternalStorage(t *testing.T) {
	spec := PocketSpec{Volumes: map[string]PocketVolumeSpec{
		"portable": {Driver: "xallet-local", Scope: "host", Transfer: "snapshot"},
		"shared":   {Driver: "external", Scope: "provider", Provider: "s3", Reference: "entity-storage/team-data"},
	}}
	if err := validatePocketVolumeSpecs(spec); err != nil {
		t.Fatalf("validate snapshot and external storage: %v", err)
	}
	for _, invalid := range []PocketVolumeSpec{
		{Driver: "external", Scope: "provider", Provider: "s3"},
		{Driver: "external", Scope: "provider", Provider: "s3", Reference: "bucket/data", Lifecycle: "application"},
		{Driver: "engine-local", Scope: "engine", Transfer: "snapshot"},
	} {
		if err := validatePocketVolumeSpecs(PocketSpec{Volumes: map[string]PocketVolumeSpec{"data": invalid}}); err == nil {
			t.Fatalf("expected invalid storage contract to be rejected: %#v", invalid)
		}
	}
}

func TestValidatePocketVolumeAttachmentRespectsAccessModes(t *testing.T) {
	singleWriter := PocketVolumeRecord{
		ManifestID: "data", Access: "single-writer",
		Attachments: []PocketVolumeAttachment{{PocketID: "pocket-a", InstanceID: "load-a", ReadOnly: false}},
	}
	if err := validatePocketVolumeAttachment(singleWriter, "load-b", false); err == nil {
		t.Fatal("expected second writable single-writer attachment to be rejected")
	}
	if err := validatePocketVolumeAttachment(singleWriter, "load-b", true); err != nil {
		t.Fatalf("expected read-only attachment alongside single writer: %v", err)
	}

	readOnlyMany := PocketVolumeRecord{ManifestID: "reference", Access: "read-only-many"}
	if err := validatePocketVolumeAttachment(readOnlyMany, "load-a", false); err == nil {
		t.Fatal("expected writable read-only-many attachment to be rejected")
	}
	if err := validatePocketVolumeAttachment(readOnlyMany, "load-a", true); err != nil {
		t.Fatalf("expected read-only read-only-many attachment: %v", err)
	}

	if err := validatePocketVolumeAttachment(PocketVolumeRecord{ManifestID: "shared", Access: "shared"}, "load-a", false); err != nil {
		t.Fatalf("expected shared volume attachment: %v", err)
	}
}
