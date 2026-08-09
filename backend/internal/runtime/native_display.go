package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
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

type NativeDisplaySession struct {
	Surface display.Surface
	Capture func(context.Context) ([]byte, error)
	Input   func(context.Context, NativeDisplayInput) error
	Record  func(context.Context, string, display.RecordingFormat) (func(context.Context) error, error)
	Close   func(context.Context) error
}

func newNativeDisplayAdapter() NativeDisplayAdapter {
	return commandNativeDisplayAdapter{goos: runtime.GOOS, run: runNativeCommand}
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
	if err := nativeDesktopAvailable(a.goos); err != nil {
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
		Capture: func(ctx context.Context) ([]byte, error) { return a.capture(ctx) },
		Input:   func(ctx context.Context, input NativeDisplayInput) error { return a.input(ctx, input) },
		Record:  a.record,
	}, nil
}

func (a commandNativeDisplayAdapter) record(ctx context.Context, path string, format display.RecordingFormat) (func(context.Context) error, error) {
	if format != display.RecordingMP4 && format != display.RecordingWebM {
		return nil, fmt.Errorf("native recording format %q is unsupported", format)
	}
	codec := "libx264"
	if format == display.RecordingWebM {
		codec = "libvpx-vp9"
	}
	args := []string{"-y", "-loglevel", "error"}
	switch a.goos {
	case "darwin":
		args = append(args, "-f", "avfoundation", "-framerate", "30", "-i", "1:none")
	case "windows":
		args = append(args, "-f", "gdigrab", "-framerate", "30", "-i", "desktop")
	default:
		displayName := os.Getenv("DISPLAY")
		if strings.TrimSpace(displayName) == "" {
			return nil, errors.New("Linux native recording requires DISPLAY")
		}
		args = append(args, "-f", "x11grab", "-framerate", "30", "-i", displayName)
	}
	args = append(args, "-c:v", codec, path)
	command := exec.CommandContext(ctx, "ffmpeg", args...)
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("start native recording: %w", err)
	}
	return func(stopCtx context.Context) error {
		if command.Process == nil {
			return nil
		}
		_ = command.Process.Signal(os.Interrupt)
		done := make(chan error, 1)
		go func() { done <- command.Wait() }()
		select {
		case err := <-done:
			return err
		case <-stopCtx.Done():
			_ = command.Process.Kill()
			return stopCtx.Err()
		}
	}, nil
}

func (a commandNativeDisplayAdapter) capture(ctx context.Context) ([]byte, error) {
	switch a.goos {
	case "darwin":
		return a.run(ctx, "screencapture", "-x", "-t", "png", "-")
	case "windows":
		return a.run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", windowsScreenshotCommand)
	default:
		return a.run(ctx, "sh", "-c", "if command -v grim >/dev/null 2>&1; then grim -; elif command -v import >/dev/null 2>&1; then import -window root png:-; else exit 127; fi")
	}
}

func (a commandNativeDisplayAdapter) input(ctx context.Context, input NativeDisplayInput) error {
	if strings.TrimSpace(input.Kind) == "" {
		return errors.New("native display input kind is required")
	}
	switch a.goos {
	case "darwin":
		return a.inputDarwin(ctx, input)
	case "windows":
		return a.inputWindows(ctx, input)
	default:
		return a.inputLinux(ctx, input)
	}
}

func (a commandNativeDisplayAdapter) inputDarwin(ctx context.Context, input NativeDisplayInput) error {
	switch input.Kind {
	case "key":
		return a.runDiscard(ctx, "osascript", "-e", "tell application \"System Events\" to keystroke "+appleScriptString(input.Key))
	case "text":
		return a.runDiscard(ctx, "osascript", "-e", "tell application \"System Events\" to keystroke "+appleScriptString(input.Text))
	default:
		return fmt.Errorf("native macOS input kind %q is unsupported", input.Kind)
	}
}

func (a commandNativeDisplayAdapter) inputWindows(ctx context.Context, input NativeDisplayInput) error {
	if input.Kind != "key" && input.Kind != "text" {
		return fmt.Errorf("native Windows input kind %q is unsupported", input.Kind)
	}
	value := input.Key
	if input.Kind == "text" {
		value = input.Text
	}
	_, err := a.run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", "Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait("+powershellString(value)+")")
	return err
}

func (a commandNativeDisplayAdapter) inputLinux(ctx context.Context, input NativeDisplayInput) error {
	if input.Kind != "key" {
		return fmt.Errorf("native Linux input kind %q is unsupported", input.Kind)
	}
	if strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" {
		return a.runDiscard(ctx, "wtype", input.Key)
	}
	return a.runDiscard(ctx, "xdotool", "key", input.Key)
}

func (a commandNativeDisplayAdapter) runDiscard(ctx context.Context, name string, args ...string) error {
	_, err := a.run(ctx, name, args...)
	return err
}

func runNativeCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	output, err := command.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("native display command %s: %w: %s", name, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("native display command %s: %w", name, err)
	}
	return output, nil
}

func nativeDesktopAvailable(goos string) error {
	switch goos {
	case "darwin":
		if strings.TrimSpace(getenv("CI")) != "" {
			return errors.New("macOS native display is unavailable in CI")
		}
	case "windows":
		if strings.EqualFold(strings.TrimSpace(getenv("SESSIONNAME")), "Services") {
			return errors.New("Windows native display is unavailable in a service session")
		}
	}
	return nil
}

var getenv = os.Getenv

const windowsScreenshotCommand = `Add-Type -AssemblyName System.Drawing; Add-Type -AssemblyName System.Windows.Forms; $b = New-Object System.Drawing.Bitmap([System.Windows.Forms.Screen]::PrimaryScreen.Bounds.Width, [System.Windows.Forms.Screen]::PrimaryScreen.Bounds.Height); $g = [System.Drawing.Graphics]::FromImage($b); $g.CopyFromScreen([System.Drawing.Point]::Empty, [System.Drawing.Point]::Empty, $b.Size); $m = New-Object System.IO.MemoryStream; $b.Save($m, [System.Drawing.Imaging.ImageFormat]::Png); [Console]::OpenStandardOutput().Write($m.ToArray(), 0, $m.Length)`

func appleScriptString(value string) string {
	return "\"" + strings.ReplaceAll(strings.ReplaceAll(value, "\\", "\\\\"), "\"", "\\\"") + "\""
}

func powershellString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
