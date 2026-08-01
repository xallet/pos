package display

import (
	"fmt"
	"regexp"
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

type Monitor struct {
	ID      string  `json:"id"`
	X       int     `json:"x,omitempty"`
	Y       int     `json:"y,omitempty"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Scale   float64 `json:"scale,omitempty"`
	Primary bool    `json:"primary,omitempty"`
}

type SurfaceSpec struct {
	ID               string           `json:"id"`
	Placement        SurfacePlacement `json:"placement"`
	DisplayNumber    int              `json:"displayNumber,omitempty"`
	Width            int              `json:"width,omitempty"`
	Height           int              `json:"height,omitempty"`
	Depth            int              `json:"depth,omitempty"`
	ConnectHost      string           `json:"connectHost,omitempty"`
	X11Port          int              `json:"x11Port,omitempty"`
	VNCPort          int              `json:"vncPort,omitempty"`
	WaylandDisplay   string           `json:"waylandDisplay,omitempty"`
	RuntimeDirectory string           `json:"runtimeDirectory,omitempty"`
	Monitors         []Monitor        `json:"monitors,omitempty"`
	OCIImage         string           `json:"ociImage,omitempty"`
}

type Surface struct {
	ID           string            `json:"id"`
	Placement    SurfacePlacement  `json:"placement"`
	Backend      SurfaceBackend    `json:"backend"`
	WorkloadID   string            `json:"workloadId,omitempty"`
	Environment  map[string]string `json:"environment,omitempty"`
	Endpoints    []Endpoint        `json:"endpoints,omitempty"`
	Handles      map[string]string `json:"handles,omitempty"`
	Monitors     []Monitor         `json:"monitors,omitempty"`
	Capabilities []string          `json:"capabilities,omitempty"`
}

func (s SurfaceSpec) WithDefaults() SurfaceSpec {
	if s.DisplayNumber == 0 {
		s.DisplayNumber = 99
	}
	if len(s.Monitors) == 1 {
		if s.Width == 0 {
			s.Width = s.Monitors[0].Width
		}
		if s.Height == 0 {
			s.Height = s.Monitors[0].Height
		}
		s.Monitors = append([]Monitor(nil), s.Monitors...)
		if s.Monitors[0].Scale == 0 {
			s.Monitors[0].Scale = 1
		}
		s.Monitors[0].Primary = true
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
			ID: "primary", Width: s.Width, Height: s.Height, Scale: 1, Primary: true,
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
	if len(s.Monitors) != 1 {
		return fmt.Errorf("this display surface implementation currently requires exactly one monitor")
	}
	monitor := s.Monitors[0]
	if monitor.ID == "" || !surfaceIDPattern.MatchString(monitor.ID) {
		return fmt.Errorf("display monitor id must match ^[a-z0-9][a-z0-9.-]*$")
	}
	if monitor.Width < 1 || monitor.Height < 1 || monitor.Scale <= 0 {
		return fmt.Errorf("display monitor geometry and scale must be positive")
	}
	if monitor.Width != s.Width || monitor.Height != s.Height {
		return fmt.Errorf("the single monitor geometry must match the surface width and height")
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
