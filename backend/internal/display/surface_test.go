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
	if spec.Acceleration.Policy != AccelerationSoftware {
		t.Fatalf("acceleration default = %#v", spec.Acceleration)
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

func TestSurfaceAccelerationPolicyValidation(t *testing.T) {
	t.Parallel()

	required := (SurfaceSpec{ID: "gpu", Placement: SurfaceOCIX11, Acceleration: AccelerationRequest{Policy: AccelerationRequired}}).WithDefaults()
	if err := required.Validate(); err != nil || !required.GPUEnabled {
		t.Fatalf("required GPU policy = %#v, %v", required, err)
	}
	invalid := SurfaceSpec{ID: "gpu", Placement: SurfaceOCIX11, Acceleration: AccelerationRequest{Policy: "sometimes"}}
	if err := invalid.Validate(); err == nil {
		t.Fatal("invalid acceleration policy was accepted")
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

func TestSurfaceAcceptsMultiMonitorLayout(t *testing.T) {
	t.Parallel()

	spec := (SurfaceSpec{
		ID: "scene", Placement: SurfaceOCIWayland,
		Monitors: []Monitor{
			{ID: "left", Width: 1280, Height: 720, Scale: 1, Primary: true},
			{ID: "right", X: 1280, Width: 1280, Height: 720, Scale: 1},
		},
	}).WithDefaults()
	if err := spec.Validate(); err != nil {
		t.Fatal(err)
	}
	if spec.Width != 2560 || spec.Height != 720 || spec.Monitors[1].Transform != "normal" {
		t.Fatalf("multi-monitor defaults = %#v", spec)
	}
}

func TestSurfaceRejectsX11MonitorTransform(t *testing.T) {
	t.Parallel()

	spec := SurfaceSpec{ID: "scene", Placement: SurfaceOCIX11, Monitors: []Monitor{{
		ID: "portrait", Width: 720, Height: 1280, Scale: 1, Transform: "90", Primary: true,
	}}}
	if err := spec.Validate(); err == nil {
		t.Fatal("X11 monitor transform was accepted even though RandR logical monitors cannot apply it")
	}
}

func TestSurfaceRejectsInvalidMultiMonitorLayouts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		monitors []Monitor
	}{
		{name: "duplicate ids", monitors: []Monitor{
			{ID: "screen", Width: 800, Height: 600, Primary: true},
			{ID: "screen", X: 800, Width: 800, Height: 600},
		}},
		{name: "overlap", monitors: []Monitor{
			{ID: "left", Width: 800, Height: 600, Primary: true},
			{ID: "right", X: 700, Width: 800, Height: 600},
		}},
		{name: "multiple primary", monitors: []Monitor{
			{ID: "left", Width: 800, Height: 600, Primary: true},
			{ID: "right", X: 800, Width: 800, Height: 600, Primary: true},
		}},
		{name: "gap at origin", monitors: []Monitor{
			{ID: "right", X: 800, Width: 800, Height: 600, Primary: true},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := (SurfaceSpec{ID: "scene", Placement: SurfaceOCIWayland, Monitors: test.monitors}).Validate(); err == nil {
				t.Fatalf("invalid layout was accepted: %#v", test.monitors)
			}
		})
	}
}
