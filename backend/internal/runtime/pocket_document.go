package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	PocketAPIVersion = "xallet.io/v1alpha1"
	PocketKind       = "Pocket"
)

// PocketDocument is the Kubernetes-style YAML resource used to author a
// Pocket. The runtime still stores PocketInput; this envelope gives the YAML
// a stable version, kind, metadata, and desired-state spec.
type PocketDocument struct {
	APIVersion string             `json:"apiVersion"`
	Kind       string             `json:"kind"`
	Metadata   PocketMetadata     `json:"metadata"`
	Spec       PocketDocumentSpec `json:"spec"`
}

type PocketMetadata struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

type PocketDocumentSpec struct {
	Setup       *PocketSetup       `json:"setup,omitempty"`
	Composition *PocketComposition `json:"composition,omitempty"`
	Organizer   *PocketOrganizer   `json:"organizer,omitempty"`
	Items       []PocketItemInput  `json:"items,omitempty"`
}

func ParsePocketYAML(payload []byte) (PocketInput, error) {
	var document any
	if err := yaml.Unmarshal(payload, &document); err != nil {
		return PocketInput{}, fmt.Errorf("decode Pocket YAML: %w", err)
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return PocketInput{}, fmt.Errorf("normalize Pocket YAML: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.DisallowUnknownFields()
	var resource PocketDocument
	if err := decoder.Decode(&resource); err != nil {
		return PocketInput{}, fmt.Errorf("decode Pocket document: %w", err)
	}
	if resource.APIVersion != PocketAPIVersion {
		return PocketInput{}, fmt.Errorf("unsupported Pocket apiVersion %q", resource.APIVersion)
	}
	if resource.Kind != PocketKind {
		return PocketInput{}, fmt.Errorf("unsupported Pocket kind %q", resource.Kind)
	}
	if strings.TrimSpace(resource.Metadata.Name) == "" {
		return PocketInput{}, fmt.Errorf("Pocket metadata.name is required")
	}
	return PocketInput{
		ID:          strings.TrimSpace(resource.Metadata.ID),
		Name:        strings.TrimSpace(resource.Metadata.Name),
		Setup:       resource.Spec.Setup,
		Composition: resource.Spec.Composition,
		Organizer:   resource.Spec.Organizer,
		Items:       resource.Spec.Items,
	}, nil
}

// decodePocketInput keeps JSON API clients source-compatible while allowing
// a versioned Pocket YAML resource to be submitted directly to /api/pockets.
func decodePocketInput(w http.ResponseWriter, r *http.Request, value *PocketInput) bool {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	switch mediaType {
	case "application/yaml", "application/x-yaml", "text/yaml":
		payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "invalid Pocket YAML: "+err.Error(), http.StatusBadRequest)
			return false
		}
		input, err := ParsePocketYAML(payload)
		if err != nil {
			http.Error(w, "invalid Pocket YAML: "+err.Error(), http.StatusBadRequest)
			return false
		}
		*value = input
		return true
	default:
		return decodeBody(w, r, value)
	}
}
