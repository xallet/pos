package display

import (
	"fmt"
	"regexp"
	"time"
)

type TransportKind string

const (
	TransportNative TransportKind = "native"
	TransportVNC    TransportKind = "vnc"
	TransportWebRTC TransportKind = "webrtc"
	TransportRDP    TransportKind = "rdp"
	TransportSPICE  TransportKind = "spice"
)

type TransportEndpoint struct {
	Name          string        `json:"name"`
	Kind          TransportKind `json:"kind"`
	Protocol      string        `json:"protocol"`
	URL           string        `json:"url"`
	Visibility    string        `json:"visibility"`
	Authenticated bool          `json:"authenticated"`
}

type ViewerSessionSpec struct {
	ID                 string        `json:"id"`
	SurfaceID          string        `json:"surfaceId"`
	Transport          TransportKind `json:"transport"`
	ViewGrant          string        `json:"viewGrant"`
	InputGrant         string        `json:"inputGrant,omitempty"`
	CaptureGrant       string        `json:"captureGrant,omitempty"`
	ProviderInstanceID string        `json:"providerInstanceId,omitempty"`
	TTLSeconds         int           `json:"ttlSeconds,omitempty"`
}

type ViewerSession struct {
	ID                 string            `json:"id"`
	SurfaceID          string            `json:"surfaceId"`
	Transport          TransportKind     `json:"transport"`
	ProviderInstanceID string            `json:"providerInstanceId,omitempty"`
	Endpoint           TransportEndpoint `json:"endpoint"`
	StartedAt          time.Time         `json:"startedAt"`
	ExpiresAt          time.Time         `json:"expiresAt,omitempty"`
	AccessToken        string            `json:"accessToken,omitempty"`
	Capabilities       []string          `json:"capabilities,omitempty"`
}

var viewerSessionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

func (s ViewerSessionSpec) Validate() error {
	if !viewerSessionIDPattern.MatchString(s.ID) {
		return fmt.Errorf("viewer session id must match ^[a-z0-9][a-z0-9.-]*$")
	}
	if !surfaceIDPattern.MatchString(s.SurfaceID) {
		return fmt.Errorf("viewer surface id must match ^[a-z0-9][a-z0-9.-]*$")
	}
	switch s.Transport {
	case TransportNative, TransportVNC, TransportWebRTC, TransportRDP, TransportSPICE:
	default:
		return fmt.Errorf("unsupported display transport %q", s.Transport)
	}
	if s.ViewGrant == "" {
		return fmt.Errorf("viewer session requires a view grant")
	}
	if s.Transport == TransportNative && s.CaptureGrant == "" {
		return fmt.Errorf("native viewer session requires a capture grant")
	}
	return nil
}
