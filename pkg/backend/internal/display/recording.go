package display

import (
	"fmt"
	"regexp"
	"time"
)

type RecordingFormat string

const (
	RecordingMP4  RecordingFormat = "mp4"
	RecordingWebM RecordingFormat = "webm"
)

type RecordingSpec struct {
	ID             string          `json:"id"`
	Format         RecordingFormat `json:"format"`
	RecordingGrant string          `json:"recordingGrant"`
}

type Recording struct {
	ID        string          `json:"id"`
	SurfaceID string          `json:"surfaceId"`
	Format    RecordingFormat `json:"format"`
	Status    string          `json:"status"`
	Artifact  *Artifact       `json:"artifact,omitempty"`
	StartedAt time.Time       `json:"startedAt"`
	StoppedAt *time.Time      `json:"stoppedAt,omitempty"`
}

func (s RecordingSpec) Validate() error {
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`).MatchString(s.ID) {
		return fmt.Errorf("recording id must match ^[a-z0-9][a-z0-9.-]*$")
	}
	switch s.Format {
	case RecordingMP4, RecordingWebM:
	default:
		return fmt.Errorf("unsupported recording format %q", s.Format)
	}
	if s.RecordingGrant == "" {
		return fmt.Errorf("recording requires a recording grant")
	}
	return nil
}
