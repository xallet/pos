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
)

type SurfaceBackend string

const (
	SurfaceBackendNative  SurfaceBackend = "native"
	SurfaceBackendX11     SurfaceBackend = "x11"
	SurfaceBackendWayland SurfaceBackend = "wayland"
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
	ID               string              `json:"id"`
	Placement        SurfacePlacement    `json:"placement"`
	DisplayNumber    int                 `json:"displayNumber,omitempty"`
	Width            int                 `json:"width,omitempty"`
	Height           int                 `json:"height,omitempty"`
	Depth            int                 `json:"depth,omitempty"`
	ConnectHost      string              `json:"connectHost,omitempty"`
	X11Port          int                 `json:"x11Port,omitempty"`
	VNCPort          int                 `json:"vncPort,omitempty"`
	WaylandDisplay   string              `json:"waylandDisplay,omitempty"`
	RuntimeDirectory string              `json:"runtimeDirectory,omitempty"`
	Monitors         []Monitor           `json:"monitors,omitempty"`
	Acceleration     AccelerationRequest `json:"acceleration,omitempty"`
	OCIImage         string              `json:"ociImage,omitempty"`
	GPUEnabled       bool                `json:"-"`
}

type Surface struct {
	ID                    string                  `json:"id"`
	Placement             SurfacePlacement        `json:"placement"`
	Backend               SurfaceBackend          `json:"backend"`
	WorkloadID            string                  `json:"workloadId,omitempty"`
	Environment           map[string]string       `json:"environment,omitempty"`
	Endpoints             []Endpoint              `json:"endpoints,omitempty"`
	Handles               map[string]string       `json:"handles,omitempty"`
	RequestedMonitors     []Monitor               `json:"requestedMonitors,omitempty"`
	Monitors              []Monitor               `json:"monitors,omitempty"`
	RequestedAcceleration AccelerationRequest     `json:"requestedAcceleration,omitempty"`
	Acceleration          AccelerationObservation `json:"acceleration,omitempty"`
	Capabilities          []string                `json:"capabilities,omitempty"`
}

func (s SurfaceSpec) WithDefaults() SurfaceSpec {
	if s.Acceleration.Policy == "" {
		s.Acceleration.Policy = AccelerationSoftware
	}
	if s.Acceleration.Policy == AccelerationRequired {
		s.GPUEnabled = true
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
	case SurfaceHostNative, SurfaceHostX11, SurfaceOCIX11, SurfaceOCIWayland:
	default:
		return fmt.Errorf("unsupported display surface placement %q", s.Placement)
	}
	switch s.Acceleration.Policy {
	case AccelerationSoftware, AccelerationAuto, AccelerationRequired:
	default:
		return fmt.Errorf("unsupported display acceleration policy %q", s.Acceleration.Policy)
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
	default:
		return SurfaceBackendNative
	}
}
