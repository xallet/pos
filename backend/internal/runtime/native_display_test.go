package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/akive/xallet/backend/internal/display"
)

func TestCommandNativeDisplayAdapterExposesCaptureAndInputHandles(t *testing.T) {
	var calls []string
	adapter := commandNativeDisplayAdapter{
		goos: "darwin",
		run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			calls = append(calls, name+" "+joinNativeArgs(args))
			if name == "screencapture" {
				return []byte("png"), nil
			}
			return nil, nil
		},
	}
	session, err := adapter.Open(context.Background(), display.SurfaceSpec{
		ID: "native", Placement: display.SurfaceHostNative,
	})
	if err != nil {
		t.Fatal(err)
	}
	if session.Surface.Capabilities == nil || session.Surface.Handles["native.capture"] == "" {
		t.Fatalf("native surface contract = %#v", session.Surface)
	}
	image, err := session.Capture(context.Background())
	if err != nil || string(image) != "png" {
		t.Fatalf("capture = %q, %v", image, err)
	}
	if err := session.Input(context.Background(), NativeDisplayInput{Kind: "text", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0] != "screencapture -x -t png -" {
		t.Fatalf("native adapter calls = %#v", calls)
	}
}

func TestDisplaySurfaceRuntimeNativeUsesAdapter(t *testing.T) {
	original := nativeDisplayAdapterFactory
	t.Cleanup(func() { nativeDisplayAdapterFactory = original })
	nativeDisplayAdapterFactory = func() NativeDisplayAdapter {
		return fakeNativeDisplayAdapter{}
	}
	handle, err := (*DisplaySurfaceRuntime)(nil).Open(context.Background(), display.SurfaceSpec{
		ID: "native", Placement: display.SurfaceHostNative,
	})
	if err != nil {
		t.Fatal(err)
	}
	if handle.Surface.Handles["native.capture"] == "" || handle.Surface.LoadID != "" {
		t.Fatalf("native surface = %#v", handle.Surface)
	}
	if got, err := handle.Capture(context.Background()); err != nil || string(got) != "png" {
		t.Fatalf("native capture = %q, %v", got, err)
	}
}

func TestDisplaySurfaceRuntimeNativeRequiresSelectedOrganizerWhenFallbackDisabled(t *testing.T) {
	runtime := NewDisplaySurfaceRuntime(nil, nil)
	runtime.SetNativeDisplayFallback(false)
	_, err := runtime.Open(context.Background(), display.SurfaceSpec{ID: "native", Placement: display.SurfaceHostNative})
	if err == nil || !strings.Contains(err.Error(), "Organizer Package is not selected") {
		t.Fatalf("expected missing display Organizer error, got %v", err)
	}
}

type fakeNativeDisplayAdapter struct{}

func (fakeNativeDisplayAdapter) Open(context.Context, display.SurfaceSpec) (NativeDisplaySession, error) {
	return NativeDisplaySession{
		Surface: display.Surface{ID: "native", Placement: display.SurfaceHostNative, Handles: map[string]string{"native.capture": "/capture"}},
		Capture: func(context.Context) ([]byte, error) { return []byte("png"), nil },
		Input:   func(context.Context, NativeDisplayInput) error { return nil },
	}, nil
}

func joinNativeArgs(args []string) string {
	result := ""
	for index, arg := range args {
		if index > 0 {
			result += " "
		}
		result += arg
	}
	return result
}
