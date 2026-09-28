package runtime

import (
	"os"
	"testing"
)

func TestDisplayArtifactLifecycle(t *testing.T) {
	server := &Server{
		displayArtifactDir: t.TempDir(),
		displayArtifacts:   map[string]displayArtifactRecord{},
	}
	artifact, err := server.saveDisplayArtifact("surface-one", []byte("png"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if artifact.SurfaceID != "surface-one" || artifact.MediaType != "image/png" || artifact.Size != 3 || artifact.URI == "" {
		t.Fatalf("artifact = %#v", artifact)
	}
	record, ok := server.displayArtifact(artifact.ID)
	if !ok {
		t.Fatal("artifact was not indexed")
	}
	if data, err := os.ReadFile(record.Path); err != nil || string(data) != "png" {
		t.Fatalf("artifact data = %q, %v", data, err)
	}
	if err := server.deleteDisplayArtifact(artifact.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := server.displayArtifact(artifact.ID); ok {
		t.Fatal("artifact remained indexed after delete")
	}
}
