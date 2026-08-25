package runtime

import (
	"context"
	"fmt"
	"runtime"

	"github.com/akive/xallet/backend/internal/display"
	"github.com/akive/xallet/backend/sdk/displayaction"
)

// NativeDisplayInput is deliberately small and platform-neutral. Adapters may
// reject input kinds they cannot safely implement on the current desktop.
type NativeDisplayInput struct {
	Kind string `json:"kind"` // key, text, or pointer
	Key  string `json:"key,omitempty"`
	Text string `json:"text,omitempty"`
	X    int    `json:"x,omitempty"`
	Y    int    `json:"y,omitempty"`
}

type NativeDisplayAdapter interface {
	Open(context.Context, display.SurfaceSpec) (NativeDisplaySession, error)
}

// DisplayPermissionAdapter is the Organizer boundary for opening the host's
// permission onboarding surface. It is intentionally separate from native
// surface sessions because permission onboarding does not require an open
// display surface.
type DisplayPermissionAdapter interface {
	OpenPermission(context.Context, string) (string, error)
}

type NativeDisplaySession struct {
	Surface display.Surface
	Capture func(context.Context) ([]byte, error)
	Input   func(context.Context, NativeDisplayInput) error
	Record  func(context.Context, string, display.RecordingFormat) (func(context.Context) error, error)
	Close   func(context.Context) error
}

func newNativeDisplayAdapter() NativeDisplayAdapter {
	return commandNativeDisplayAdapter{goos: runtime.GOOS, run: displayaction.ExecCommandRunner{}.Run}
}

var nativeDisplayAdapterFactory = newNativeDisplayAdapter

type commandNativeDisplayAdapter struct {
	goos string
	run  func(context.Context, string, ...string) ([]byte, error)
}

func (a commandNativeDisplayAdapter) Open(ctx context.Context, spec display.SurfaceSpec) (NativeDisplaySession, error) {
	if spec.Placement != display.SurfaceHostNative {
		return NativeDisplaySession{}, fmt.Errorf("native display adapter cannot open %q", spec.Placement)
	}
	if err := a.actions().DesktopAvailable(); err != nil {
		return NativeDisplaySession{}, err
	}
	surface := display.Surface{
		ID:                    spec.ID,
		Placement:             spec.Placement,
		Backend:               spec.Backend(),
		RequestedMonitors:     append([]display.Monitor(nil), spec.Monitors...),
		Monitors:              append([]display.Monitor(nil), spec.Monitors...),
		RequestedAcceleration: spec.Acceleration,
		Capabilities: []string{
			"display.surface", "display.surface.native", "display.surface.capture",
			"display.surface.input", "display.acceleration.software",
		},
		Handles: map[string]string{
			"native.capture": "/api/display/surfaces/" + spec.ID + "/capture",
			"native.input":   "/api/display/surfaces/" + spec.ID + "/input",
		},
	}
	return NativeDisplaySession{
		Surface: surface,
		Capture: func(ctx context.Context) ([]byte, error) { return a.actions().Capture(ctx) },
		Input: func(ctx context.Context, input NativeDisplayInput) error {
			return a.actions().Input(ctx, displayaction.Input{Kind: input.Kind, Key: input.Key, Text: input.Text})
		},
		Record: func(_ context.Context, path string, format display.RecordingFormat) (func(context.Context) error, error) {
			process, err := a.actions().StartRecording(path, string(format))
			if err != nil {
				return nil, err
			}
			return func(stopCtx context.Context) error { return displayaction.StopRecording(stopCtx, process) }, nil
		},
	}, nil
}

func (a commandNativeDisplayAdapter) actions() displayaction.Actions {
	return displayaction.New(displayaction.Config{
		OS:     a.goos,
		Runner: nativeDisplayCommandRunner{run: a.run},
	})
}

type nativeDisplayCommandRunner struct {
	run func(context.Context, string, ...string) ([]byte, error)
}

func (r nativeDisplayCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if r.run == nil {
		return displayaction.ExecCommandRunner{}.Run(ctx, name, args...)
	}
	return r.run(ctx, name, args...)
}

func (r nativeDisplayCommandRunner) Start(name string, args ...string) (displayaction.RunningCommand, error) {
	return displayaction.ExecCommandRunner{}.Start(name, args...)
}
