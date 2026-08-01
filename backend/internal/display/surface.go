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
)

type SurfaceSpec struct {
	ID            string           `json:"id"`
	Placement     SurfacePlacement `json:"placement"`
	DisplayNumber int              `json:"displayNumber,omitempty"`
	Width         int              `json:"width,omitempty"`
	Height        int              `json:"height,omitempty"`
	Depth         int              `json:"depth,omitempty"`
	ConnectHost   string           `json:"connectHost,omitempty"`
	X11Port       int              `json:"x11Port,omitempty"`
	VNCPort       int              `json:"vncPort,omitempty"`
	OCIImage      string           `json:"ociImage,omitempty"`
}

type Surface struct {
	ID          string            `json:"id"`
	Placement   SurfacePlacement  `json:"placement"`
	WorkloadID  string            `json:"workloadId,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
	Endpoints   []Endpoint        `json:"endpoints,omitempty"`
}

func (s SurfaceSpec) WithDefaults() SurfaceSpec {
	if s.DisplayNumber == 0 {
		s.DisplayNumber = 99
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
	if s.OCIImage == "" {
		s.OCIImage = "xallet/display-x11:local"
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
	case SurfaceHostNative, SurfaceHostX11, SurfaceOCIX11:
	default:
		return fmt.Errorf("unsupported display surface placement %q", s.Placement)
	}
	if s.DisplayNumber < 1 || s.DisplayNumber > 999 {
		return fmt.Errorf("display number must be between 1 and 999")
	}
	if s.Width < 1 || s.Height < 1 || s.Depth < 1 {
		return fmt.Errorf("display surface geometry must be positive")
	}
	if s.X11Port < 1 || s.X11Port > 65535 || s.VNCPort < 1 || s.VNCPort > 65535 {
		return fmt.Errorf("display surface ports must be between 1 and 65535")
	}
	if s.X11Port != 6000+s.DisplayNumber {
		return fmt.Errorf("X11 port must equal 6000 plus the display number")
	}
	return nil
}
