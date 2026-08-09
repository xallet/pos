package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/akive/xallet/backend/internal/display"
	"github.com/google/uuid"
)

type displayRecordingRecord struct {
	Recording display.Recording
	Path      string
	Stop      func(context.Context) error
}

func (s *Server) startDisplayRecording(ctx context.Context, surfaceID string, spec display.RecordingSpec) (display.Recording, error) {
	if err := spec.Validate(); err != nil {
		return display.Recording{}, err
	}
	s.surfaceMu.Lock()
	handle := s.surfaces[surfaceID]
	access := s.surfaceAccess[surfaceID]
	s.surfaceMu.Unlock()
	if handle == nil {
		return display.Recording{}, fmt.Errorf("display surface %s was not found", surfaceID)
	}
	if err := s.authorizeDisplaySurfaceAccess(surfaceID, displaySurfaceGrant(access, display.DisplayGrantView), display.DisplayGrantView); err != nil {
		return display.Recording{}, err
	}
	if err := s.authorizeDisplaySurfaceAccess(surfaceID, spec.RecordingGrant, display.DisplayGrantRecording); err != nil {
		return display.Recording{}, err
	}
	capability := probeDisplayRecordingCapability(ctx, time.Now().UTC())
	if capability.Status != DisplayRecordingReady {
		return display.Recording{}, &displayRecordingCapabilityError{Capability: capability}
	}
	if err := os.MkdirAll(s.displayArtifactDir, 0o750); err != nil {
		return display.Recording{}, err
	}
	path := filepath.Join(s.displayArtifactDir, uuid.NewString()+"."+string(spec.Format))
	stop, err := handle.Record(ctx, path, spec.Format)
	if err != nil {
		return display.Recording{}, err
	}
	recording := display.Recording{ID: spec.ID, SurfaceID: surfaceID, Format: spec.Format, Status: "recording", StartedAt: time.Now().UTC()}
	s.recordingMu.Lock()
	if _, exists := s.displayRecordings[spec.ID]; exists {
		s.recordingMu.Unlock()
		_ = stop(context.Background())
		return display.Recording{}, fmt.Errorf("display recording %s already exists", spec.ID)
	}
	s.displayRecordings[spec.ID] = displayRecordingRecord{Recording: recording, Path: path, Stop: stop}
	s.recordingMu.Unlock()
	return recording, nil
}

func (s *Server) stopDisplayRecording(ctx context.Context, id string) (display.Recording, error) {
	s.recordingMu.Lock()
	record, ok := s.displayRecordings[id]
	if ok {
		delete(s.displayRecordings, id)
	}
	s.recordingMu.Unlock()
	if !ok {
		return display.Recording{}, fmt.Errorf("display recording %s was not found", id)
	}
	if err := record.Stop(ctx); err != nil {
		return display.Recording{}, err
	}
	data, err := os.ReadFile(record.Path)
	if err != nil {
		return display.Recording{}, fmt.Errorf("read completed recording: %w", err)
	}
	mediaType := "video/mp4"
	if record.Recording.Format == display.RecordingWebM {
		mediaType = "video/webm"
	}
	artifact, err := s.saveDisplayArtifact(record.Recording.SurfaceID, data, mediaType)
	if err != nil {
		return display.Recording{}, err
	}
	_ = os.Remove(record.Path)
	stopped := time.Now().UTC()
	record.Recording.Status = "stopped"
	record.Recording.StoppedAt = &stopped
	record.Recording.Artifact = &display.Artifact{Name: artifact.ID, MediaType: artifact.MediaType, URI: artifact.URI}
	return record.Recording, nil
}
