// Package display defines the provider-neutral contract for host display
// observation. It intentionally carries readiness summaries, not screenshots,
// input events, window names, or desktop session data.
package display

import (
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.display.v1"

const (
	OperationSurfaceOpen    = "surface.open"
	OperationSurfaceCapture = "surface.capture"
	OperationSurfaceInput   = "surface.input"
	OperationRecordStart    = "record.start"
	OperationRecordStop     = "record.stop"
	OperationSurfaceClose   = "surface.close"
	OperationPermissionOpen = "permission.open"
)

type Request struct {
	Protocol      string    `json:"protocol"`
	RequestID     string    `json:"requestId"`
	Operation     string    `json:"operation,omitempty"`
	SurfaceID     string    `json:"surfaceId,omitempty"`
	Placement     string    `json:"placement,omitempty"`
	DisplayNumber int       `json:"displayNumber,omitempty"`
	Width         int       `json:"width,omitempty"`
	Height        int       `json:"height,omitempty"`
	Depth         int       `json:"depth,omitempty"`
	Monitors      []Monitor `json:"monitors,omitempty"`
	Acceleration  string    `json:"acceleration,omitempty"`
	OutputPath    string    `json:"outputPath,omitempty"`
	Format        string    `json:"format,omitempty"`
	InputKind     string    `json:"inputKind,omitempty"`
	Key           string    `json:"key,omitempty"`
	Text          string    `json:"text,omitempty"`
	Permission    string    `json:"permission,omitempty"`
}

type Response struct {
	Protocol         string              `json:"protocol"`
	RequestID        string              `json:"requestId"`
	OK               bool                `json:"ok"`
	Error            string              `json:"error,omitempty"`
	Platform         string              `json:"platform"`
	Containerized    bool                `json:"containerized"`
	Native           bool                `json:"native"`
	Capabilities     []string            `json:"capabilities,omitempty"`
	X11              Endpoint            `json:"x11"`
	Wayland          Endpoint            `json:"wayland"`
	Recording        RecordingCapability `json:"recording"`
	Reason           string              `json:"reason,omitempty"`
	ObservedAt       time.Time           `json:"observedAt"`
	Surface          *Surface            `json:"surface,omitempty"`
	Capture          []byte              `json:"capture,omitempty"`
	RecordingID      string              `json:"recordingId,omitempty"`
	Accepted         bool                `json:"accepted,omitempty"`
	Completed        bool                `json:"completed,omitempty"`
	Permission       string              `json:"permission,omitempty"`
	PermissionOpened bool                `json:"permissionOpened,omitempty"`
	Message          string              `json:"message,omitempty"`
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

type Surface struct {
	ID                string            `json:"id"`
	Placement         string            `json:"placement"`
	Backend           string            `json:"backend"`
	Handles           map[string]string `json:"handles,omitempty"`
	Monitors          []Monitor         `json:"monitors,omitempty"`
	RequestedMonitors []Monitor         `json:"requestedMonitors,omitempty"`
	Capabilities      []string          `json:"capabilities,omitempty"`
	Acceleration      string            `json:"acceleration,omitempty"`
}

type Endpoint struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type RecordingCapability struct {
	Status           string    `json:"status"`
	EncoderAvailable bool      `json:"encoderAvailable"`
	CaptureAvailable bool      `json:"captureAvailable"`
	Permission       string    `json:"permission"`
	Formats          []string  `json:"formats,omitempty"`
	Message          string    `json:"message,omitempty"`
	CheckedAt        time.Time `json:"checkedAt"`
}

func NewRequest(requestID string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID)}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported display protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("display request id is required")
	}
	return nil
}

func (request Request) ValidateAction() error {
	if err := request.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(request.Operation) == "" {
		return fmt.Errorf("display action operation is required")
	}
	if request.Operation == OperationPermissionOpen {
		if strings.TrimSpace(request.Permission) == "" {
			return fmt.Errorf("display permission is required")
		}
		return nil
	}
	if strings.TrimSpace(request.SurfaceID) == "" {
		return fmt.Errorf("display surface id is required")
	}
	return nil
}
