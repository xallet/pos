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
