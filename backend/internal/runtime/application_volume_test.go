package runtime

import "testing"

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
