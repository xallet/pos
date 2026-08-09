package display

import "testing"

func TestRecordingSpecValidation(t *testing.T) {
	valid := RecordingSpec{ID: "recording-one", Format: RecordingWebM, RecordingGrant: "grant-recording"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	valid.Format = "avi"
	if err := valid.Validate(); err == nil {
		t.Fatal("unsupported recording format accepted")
	}
}
