package display

import (
	"fmt"
	"math"
	"regexp"
	"time"
)

var surfaceIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

type SurfacePlacement string

const (
	SurfaceHostNative SurfacePlacement = "host-native"
	SurfaceHostX11    SurfacePlacement = "host-x11"
	SurfaceOCIX11     SurfacePlacement = "oci-x11"
	SurfaceOCIWayland SurfacePlacement = "oci-wayland"
	// SurfaceVirtualizer attaches the display contract to a live virtualizer
	// Load. Xallet owns the viewer gateway, while the virtualizer continues to
	// own the guest lifecycle and its private graphics transport.
	SurfaceVirtualizer SurfacePlacement = "virtualizer"
)

type SurfaceBackend string

const (
	SurfaceBackendNative      SurfaceBackend = "native"
	SurfaceBackendX11         SurfaceBackend = "x11"
	SurfaceBackendWayland     SurfaceBackend = "wayland"
	SurfaceBackendVirtualizer SurfaceBackend = "virtualizer"
)

type AccelerationPolicy string

const (
	AccelerationSoftware AccelerationPolicy = "software"
	AccelerationAuto     AccelerationPolicy = "auto"
	AccelerationRequired AccelerationPolicy = "required"
)

type AccelerationRequest struct {
	Policy AccelerationPolicy `json:"policy"`
}

type AccelerationObservation struct {
	Mode       string    `json:"mode,omitempty"`
	Renderer   string    `json:"renderer,omitempty"`
	Device     string    `json:"device,omitempty"`
	Driver     string    `json:"driver,omitempty"`
	APIs       []string  `json:"apis,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
	Reason     string    `json:"reason,omitempty"`
}

const (
	DisplayGrantView        = "display.view"
	DisplayGrantInput       = "display.input"
	DisplayGrantCapture     = "display.capture"
	DisplayGrantRecording   = "display.recording"
	AudioGrantPlayback      = "display.audio.playback"
	AudioGrantMicrophone    = "display.audio.microphone"
	AudioGrantSystemCapture = "display.audio.system-capture"
)

type AccessGrantReferences struct {
	View      string `json:"view,omitempty"`
	Input     string `json:"input,omitempty"`
	Capture   string `json:"capture,omitempty"`
	Recording string `json:"recording,omitempty"`
}

type AudioFormat struct {
	SampleFormat string `json:"sampleFormat,omitempty"`
	SampleRate   int    `json:"sampleRate,omitempty"`
	Channels     int    `json:"channels,omitempty"`
}

type AudioGrantReferences struct {
	Playback      string `json:"playback,omitempty"`
	Microphone    string `json:"microphone,omitempty"`
	SystemCapture string `json:"systemCapture,omitempty"`
}

type AudioRequest struct {
	Playback      bool                 `json:"playback,omitempty"`
	Microphone    bool                 `json:"microphone,omitempty"`
	SystemCapture bool                 `json:"systemCapture,omitempty"`
	OutputDevice  string               `json:"outputDevice,omitempty"`
	InputDevice   string               `json:"inputDevice,omitempty"`
	OutputMuted   bool                 `json:"outputMuted,omitempty"`
	InputMuted    bool                 `json:"inputMuted,omitempty"`
	OutputLevel   int                  `json:"outputLevel,omitempty"`
	InputLevel    int                  `json:"inputLevel,omitempty"`
	Format        AudioFormat          `json:"format,omitempty"`
	Grants        AudioGrantReferences `json:"grants,omitempty"`
}

func (a AudioRequest) Enabled() bool {
	return a.Playback || a.Microphone || a.SystemCapture
}

type AudioDevice struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	State        string `json:"state,omitempty"`
	SampleFormat string `json:"sampleFormat,omitempty"`
	SampleRate   int    `json:"sampleRate,omitempty"`
	Channels     int    `json:"channels,omitempty"`
}

type AudioObservation struct {
	Ready         bool          `json:"ready"`
	Backend       string        `json:"backend,omitempty"`
	Playback      bool          `json:"playback,omitempty"`
	Microphone    bool          `json:"microphone,omitempty"`
	SystemCapture bool          `json:"systemCapture,omitempty"`
	Devices       []AudioDevice `json:"devices,omitempty"`
	ObservedAt    time.Time     `json:"observedAt,omitempty"`
	Reason        string        `json:"reason,omitempty"`
}

type Monitor struct {
	ID        string  `json:"id"`
	X         int     `json:"x,omitempty"`
	Y         int     `json:"y,omitempty"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Scale     float64 `json:"scale,omitempty"`
	Transform string  `json:"transform,omitempty"`
	Primary   bool    `json:"primary,omitempty"`
}

type SurfaceSpec struct {
	ID               string                `json:"id"`
	Placement        SurfacePlacement      `json:"placement"`
	DisplayNumber    int                   `json:"displayNumber,omitempty"`
	Width            int                   `json:"width,omitempty"`
	Height           int                   `json:"height,omitempty"`
	Depth            int                   `json:"depth,omitempty"`
	ConnectHost      string                `json:"connectHost,omitempty"`
	X11Port          int                   `json:"x11Port,omitempty"`
	VNCPort          int                   `json:"vncPort,omitempty"`
	WaylandDisplay   string                `json:"waylandDisplay,omitempty"`
	RuntimeDirectory string                `json:"runtimeDirectory,omitempty"`
	Monitors         []Monitor             `json:"monitors,omitempty"`
	Acceleration     AccelerationRequest   `json:"acceleration,omitempty"`
	Audio            AudioRequest          `json:"audio,omitempty"`
	Access           AccessGrantReferences `json:"access,omitempty"`
	OCIImage         string                `json:"ociImage,omitempty"`
	// VirtualizerLoad is an existing, live virtualizer Load that exposes a
	// private VNC, RDP, or SPICE graphics endpoint.
	VirtualizerLoad         string `json:"virtualizerLoad,omitempty"`
	GatewayLoad             string `json:"gatewayLoad,omitempty"`
	GatewayPort             int    `json:"gatewayPort,omitempty"`
	GatewayTokenEnvironment string `json:"gatewayTokenEnvironment,omitempty"`
	GPUEnabled              bool   `json:"-"`
}

type Surface struct {
	ID                    string                  `json:"id"`
	Placement             SurfacePlacement        `json:"placement"`
	Backend               SurfaceBackend          `json:"backend"`
	LoadID                string                  `json:"loadId,omitempty"`
	Environment           map[string]string       `json:"environment,omitempty"`
	Endpoints             []Endpoint              `json:"endpoints,omitempty"`
	Handles               map[string]string       `json:"handles,omitempty"`
	RequestedMonitors     []Monitor               `json:"requestedMonitors,omitempty"`
	Monitors              []Monitor               `json:"monitors,omitempty"`
	RequestedAcceleration AccelerationRequest     `json:"requestedAcceleration,omitempty"`
	Acceleration          AccelerationObservation `json:"acceleration,omitempty"`
	RequestedAudio        AudioRequest            `json:"requestedAudio,omitempty"`
	Audio                 AudioObservation        `json:"audio,omitempty"`
	Capabilities          []string                `json:"capabilities,omitempty"`
}

func (s SurfaceSpec) WithDefaults() SurfaceSpec {
	if s.Acceleration.Policy == "" {
		s.Acceleration.Policy = AccelerationSoftware
	}
	if s.Acceleration.Policy == AccelerationRequired {
		s.GPUEnabled = true
	}
	if s.Audio.Enabled() {
		if s.Audio.OutputLevel == 0 && !s.Audio.OutputMuted {
			s.Audio.OutputLevel = 100
		}
		if s.Audio.InputLevel == 0 && !s.Audio.InputMuted {
			s.Audio.InputLevel = 100
		}
		if s.Audio.Format.SampleFormat == "" {
			s.Audio.Format.SampleFormat = "s16le"
		}
		if s.Audio.Format.SampleRate == 0 {
			s.Audio.Format.SampleRate = 48000
		}
		if s.Audio.Format.Channels == 0 {
			s.Audio.Format.Channels = 2
		}
	}
	if s.DisplayNumber == 0 {
		s.DisplayNumber = 99
	}
	if len(s.Monitors) > 0 {
		s.Monitors = append([]Monitor(nil), s.Monitors...)
		maximumX, maximumY := 0, 0
		for index := range s.Monitors {
			if s.Monitors[index].Scale == 0 {
				s.Monitors[index].Scale = 1
			}
			if s.Monitors[index].Transform == "" {
				s.Monitors[index].Transform = "normal"
			}
			maximumX = max(maximumX, s.Monitors[index].X+s.Monitors[index].Width)
			maximumY = max(maximumY, s.Monitors[index].Y+s.Monitors[index].Height)
		}
		if len(s.Monitors) == 1 {
			s.Monitors[0].Primary = true
		}
		if s.Width == 0 {
			s.Width = maximumX
		}
		if s.Height == 0 {
			s.Height = maximumY
		}
	}
	if s.Width == 0 {
		s.Width = 1920
	}
	if s.Height == 0 {
		s.Height = 1080
	}
	if s.Depth == 0 {
		s.Depth = 24
	}
	if s.X11Port == 0 {
		s.X11Port = 6000 + s.DisplayNumber
	}
	if s.VNCPort == 0 {
		s.VNCPort = 5900 + s.DisplayNumber
	}
	if s.WaylandDisplay == "" {
		s.WaylandDisplay = "wayland-0"
	}
	if s.RuntimeDirectory == "" {
		s.RuntimeDirectory = "/run/xallet-wayland"
	}
	if len(s.Monitors) == 0 {
		s.Monitors = []Monitor{{
			ID: "primary", Width: s.Width, Height: s.Height, Scale: 1,
			Transform: "normal", Primary: true,
		}}
	}
	if s.OCIImage == "" {
		if s.Placement == SurfaceOCIWayland {
			s.OCIImage = "xallet/display-wayland:local"
		} else {
			s.OCIImage = "xallet/display-x11:local"
		}
	}
	if s.Placement == SurfaceVirtualizer {
		if s.GatewayPort == 0 {
			s.GatewayPort = 6080
		}
		if s.GatewayTokenEnvironment == "" {
			s.GatewayTokenEnvironment = "XALLET_VNC_GATEWAY_TOKEN"
		}
	}
	return s
}

func (s SurfaceSpec) Validate() error {
	s = s.WithDefaults()
	if s.ID == "" {
		return fmt.Errorf("display surface id is required")
	}
	if !surfaceIDPattern.MatchString(s.ID) {
		return fmt.Errorf("display surface id must match ^[a-z0-9][a-z0-9.-]*$")
	}
	switch s.Placement {
	case SurfaceHostNative, SurfaceHostX11, SurfaceOCIX11, SurfaceOCIWayland, SurfaceVirtualizer:
	default:
		return fmt.Errorf("unsupported display surface placement %q", s.Placement)
	}
	switch s.Acceleration.Policy {
	case AccelerationSoftware, AccelerationAuto, AccelerationRequired:
	default:
		return fmt.Errorf("unsupported display acceleration policy %q", s.Acceleration.Policy)
	}
	if err := s.Audio.validate(); err != nil {
		return err
	}
	if s.Audio.Enabled() && s.Placement != SurfaceOCIX11 && s.Placement != SurfaceOCIWayland {
		return fmt.Errorf("display audio runtime currently requires an OCI X11 or Wayland surface")
	}
	if s.DisplayNumber < 1 || s.DisplayNumber > 999 {
		return fmt.Errorf("display number must be between 1 and 999")
	}
	if s.Width < 1 || s.Height < 1 || s.Depth < 1 {
		return fmt.Errorf("display surface geometry must be positive")
	}
	if s.Placement == SurfaceHostX11 || s.Placement == SurfaceOCIX11 {
		if s.X11Port < 1 || s.X11Port > 65535 || s.VNCPort < 1 || s.VNCPort > 65535 {
			return fmt.Errorf("display surface ports must be between 1 and 65535")
		}
		if s.X11Port != 6000+s.DisplayNumber {
			return fmt.Errorf("X11 port must equal 6000 plus the display number")
		}
	}
	if len(s.Monitors) < 1 || len(s.Monitors) > 32 {
		return fmt.Errorf("display surface requires between 1 and 32 monitors")
	}
	ids := map[string]bool{}
	primaryCount, maximumX, maximumY := 0, 0, 0
	for index, monitor := range s.Monitors {
		if monitor.ID == "" || !surfaceIDPattern.MatchString(monitor.ID) {
			return fmt.Errorf("display monitor id must match ^[a-z0-9][a-z0-9.-]*$")
		}
		if ids[monitor.ID] {
			return fmt.Errorf("display monitor id %q is duplicated", monitor.ID)
		}
		ids[monitor.ID] = true
		if monitor.X < 0 || monitor.Y < 0 || monitor.Width < 1 || monitor.Height < 1 ||
			monitor.Scale <= 0 || math.IsNaN(monitor.Scale) || math.IsInf(monitor.Scale, 0) {
			return fmt.Errorf("display monitor %q geometry and scale must be finite and positive", monitor.ID)
		}
		switch monitor.Transform {
		case "normal", "90", "180", "270", "flipped", "flipped-90", "flipped-180", "flipped-270":
		default:
			return fmt.Errorf("display monitor %q transform %q is unsupported", monitor.ID, monitor.Transform)
		}
		if s.Backend() == SurfaceBackendX11 && monitor.Transform != "normal" {
			return fmt.Errorf("display monitor %q transform %q is unsupported on X11 surfaces", monitor.ID, monitor.Transform)
		}
		if monitor.Primary {
			primaryCount++
		}
		maximumX = max(maximumX, monitor.X+monitor.Width)
		maximumY = max(maximumY, monitor.Y+monitor.Height)
		for previous := 0; previous < index; previous++ {
			other := s.Monitors[previous]
			if monitor.X < other.X+other.Width && other.X < monitor.X+monitor.Width &&
				monitor.Y < other.Y+other.Height && other.Y < monitor.Y+monitor.Height {
				return fmt.Errorf("display monitors %q and %q overlap", other.ID, monitor.ID)
			}
		}
	}
	if primaryCount != 1 {
		return fmt.Errorf("display surface requires exactly one primary monitor")
	}
	if maximumX != s.Width || maximumY != s.Height {
		return fmt.Errorf("display monitor layout bounds %dx%d must match surface width and height %dx%d", maximumX, maximumY, s.Width, s.Height)
	}
	if !layoutTouchesOrigin(s.Monitors) {
		return fmt.Errorf("display monitor layout must begin at the 0,0 origin")
	}
	if s.Placement == SurfaceOCIWayland {
		if !surfaceIDPattern.MatchString(s.WaylandDisplay) {
			return fmt.Errorf("Wayland display must match ^[a-z0-9][a-z0-9.-]*$")
		}
		if s.RuntimeDirectory == "" || s.RuntimeDirectory[0] != '/' {
			return fmt.Errorf("Wayland runtime directory must be an absolute path")
		}
	}
	if s.Placement == SurfaceVirtualizer {
		if !surfaceIDPattern.MatchString(s.VirtualizerLoad) {
			return fmt.Errorf("virtualizer surface requires a valid virtualizerLoad")
		}
		if s.GatewayPort < 1 || s.GatewayPort > 65535 {
			return fmt.Errorf("virtualizer display gateway port must be between 1 and 65535")
		}
		if s.GatewayTokenEnvironment == "" {
			return fmt.Errorf("virtualizer display gateway token environment is required")
		}
	}
	return nil
}

func (a AudioRequest) validate() error {
	if !a.Enabled() {
		if a.OutputDevice != "" || a.InputDevice != "" || a.OutputLevel != 0 || a.InputLevel != 0 ||
			a.OutputMuted || a.InputMuted || a.Format != (AudioFormat{}) || a.Grants != (AudioGrantReferences{}) {
			return fmt.Errorf("display audio controls require playback, microphone, or system capture")
		}
		return nil
	}
	if a.OutputLevel < 0 || a.OutputLevel > 100 || a.InputLevel < 0 || a.InputLevel > 100 {
		return fmt.Errorf("display audio levels must be between 0 and 100")
	}
	switch a.Format.SampleFormat {
	case "s16le", "s24le", "float32le":
	default:
		return fmt.Errorf("display audio sample format %q is unsupported", a.Format.SampleFormat)
	}
	if a.Format.SampleRate < 8000 || a.Format.SampleRate > 192000 || a.Format.Channels < 1 || a.Format.Channels > 8 {
		return fmt.Errorf("display audio format requires 8000-192000 Hz and 1-8 channels")
	}
	if a.Playback && a.Grants.Playback == "" {
		return fmt.Errorf("display audio playback requires a playback grant")
	}
	if a.Microphone && a.Grants.Microphone == "" {
		return fmt.Errorf("display microphone capture requires a microphone grant")
	}
	if a.SystemCapture && a.Grants.SystemCapture == "" {
		return fmt.Errorf("display system-output capture requires a systemCapture grant")
	}
	return nil
}

func layoutTouchesOrigin(monitors []Monitor) bool {
	for _, monitor := range monitors {
		if monitor.X == 0 && monitor.Y == 0 {
			return true
		}
	}
	return false
}

func (s SurfaceSpec) Backend() SurfaceBackend {
	switch s.Placement {
	case SurfaceHostX11, SurfaceOCIX11:
		return SurfaceBackendX11
	case SurfaceOCIWayland:
		return SurfaceBackendWayland
	case SurfaceVirtualizer:
		return SurfaceBackendVirtualizer
	default:
		return SurfaceBackendNative
	}
}
