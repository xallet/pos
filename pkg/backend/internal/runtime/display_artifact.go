package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

type DisplayArtifact struct {
	ID        string    `json:"id"`
	SurfaceID string    `json:"surfaceId"`
	MediaType string    `json:"mediaType"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	URI       string    `json:"uri"`
}

type displayArtifactRecord struct {
	DisplayArtifact
	Path string
}

func (s *Server) saveDisplayArtifact(surfaceID string, data []byte, mediaType string) (DisplayArtifact, error) {
	if len(data) == 0 {
		return DisplayArtifact{}, fmt.Errorf("display capture returned no data")
	}
	if err := os.MkdirAll(s.displayArtifactDir, 0o750); err != nil {
		return DisplayArtifact{}, fmt.Errorf("create display artifact directory: %w", err)
	}
	id := uuid.NewString()
	path := filepath.Join(s.displayArtifactDir, id+".png")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return DisplayArtifact{}, fmt.Errorf("write display artifact: %w", err)
	}
	artifact := DisplayArtifact{
		ID: id, SurfaceID: surfaceID, MediaType: mediaType,
		Size: int64(len(data)), CreatedAt: time.Now().UTC(),
		URI: "/api/display/artifacts/" + id,
	}
	s.artifactMu.Lock()
	s.displayArtifacts[id] = displayArtifactRecord{DisplayArtifact: artifact, Path: path}
	s.artifactMu.Unlock()
	return artifact, nil
}

func (s *Server) displayArtifact(id string) (displayArtifactRecord, bool) {
	s.artifactMu.Lock()
	defer s.artifactMu.Unlock()
	record, ok := s.displayArtifacts[id]
	return record, ok
}

func (s *Server) deleteDisplayArtifact(id string) error {
	s.artifactMu.Lock()
	record, ok := s.displayArtifacts[id]
	if ok {
		delete(s.displayArtifacts, id)
	}
	s.artifactMu.Unlock()
	if !ok {
		return fmt.Errorf("display artifact %s was not found", id)
	}
	if err := os.Remove(record.Path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove display artifact: %w", err)
	}
	return nil
}
