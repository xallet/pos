package display

import "testing"

func TestSurfaceSpecDefaultsAndValidation(t *testing.T) {
	t.Parallel()

	spec := (SurfaceSpec{ID: "browser-display", Placement: SurfaceOCIX11}).WithDefaults()
	if err := spec.Validate(); err != nil {
		t.Fatal(err)
	}
	if spec.DisplayNumber != 99 || spec.X11Port != 6099 || spec.VNCPort != 5999 {
		t.Fatalf("surface defaults = %#v", spec)
	}
	if spec.Backend() != SurfaceBackendX11 || len(spec.Monitors) != 1 || !spec.Monitors[0].Primary {
		t.Fatalf("surface topology defaults = %#v", spec)
	}
	for _, invalid := range []SurfaceSpec{
		{ID: "Browser Display", Placement: SurfaceHostNative},
		{ID: "browser", Placement: "unknown"},
		{ID: "browser", Placement: SurfaceOCIX11, DisplayNumber: 99, X11Port: 6100},
	} {
		if err := invalid.Validate(); err == nil {
			t.Fatalf("invalid surface was accepted: %#v", invalid)
		}
	}
}

func TestWaylandSurfaceDefaultsAndValidation(t *testing.T) {
	t.Parallel()

	spec := (SurfaceSpec{
		ID: "scene", Placement: SurfaceOCIWayland,
		Monitors: []Monitor{{ID: "stage", Width: 1280, Height: 720}},
	}).WithDefaults()
	if err := spec.Validate(); err != nil {
		t.Fatal(err)
	}
	if spec.Backend() != SurfaceBackendWayland || spec.Width != 1280 || spec.Height != 720 {
		t.Fatalf("Wayland surface defaults = %#v", spec)
	}
	if spec.OCIImage != "xallet/display-wayland:local" ||
		spec.WaylandDisplay != "wayland-0" ||
		spec.RuntimeDirectory != "/run/xallet-wayland" {
		t.Fatalf("Wayland runtime defaults = %#v", spec)
	}
	if spec.Monitors[0].Scale != 1 || !spec.Monitors[0].Primary {
		t.Fatalf("Wayland monitor defaults = %#v", spec.Monitors[0])
	}
}

func TestSurfaceRejectsUnsupportedMultiMonitorLayout(t *testing.T) {
	t.Parallel()

	err := (SurfaceSpec{
		ID: "scene", Placement: SurfaceOCIWayland,
		Monitors: []Monitor{
			{ID: "left", Width: 1280, Height: 720, Scale: 1},
			{ID: "right", X: 1280, Width: 1280, Height: 720, Scale: 1},
		},
	}).Validate()
	if err == nil {
		t.Fatal("multi-monitor surface was accepted before compositor support exists")
	}
}
