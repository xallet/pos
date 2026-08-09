package display

import "testing"

func TestViewerSessionSpecValidation(t *testing.T) {
	valid := ViewerSessionSpec{ID: "viewer-one", SurfaceID: "main-window", Transport: TransportWebRTC, ViewGrant: "grant-view"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []ViewerSessionSpec{
		{ID: "viewer-one", SurfaceID: "main-window", Transport: TransportWebRTC},
		{ID: "viewer-one", SurfaceID: "main-window", Transport: "unknown", ViewGrant: "grant-view"},
		{ID: "viewer-one", SurfaceID: "bad/id", Transport: TransportNative, ViewGrant: "grant-view"},
	} {
		if err := invalid.Validate(); err == nil {
			t.Fatalf("invalid viewer session accepted: %#v", invalid)
		}
	}
	if err := (ViewerSessionSpec{ID: "viewer-one", SurfaceID: "main-window", Transport: TransportNative, ViewGrant: "grant-view"}).Validate(); err == nil {
		t.Fatal("native viewer without capture grant accepted")
	}
}
