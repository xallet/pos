package httpinterface

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestV1ModelsUseWireLevelRoleAndTrustValues(t *testing.T) {
	value := V1CompositionView{
		Packages: []V1CompositionPackageReference{{ID: "xallet.io/example", Version: "1.0.0", Optional: true}},
		ActivePackages: []V1CompositionPackage{{
			ID: "xallet.io/example", Version: "1.0.0", Trust: "trusted", Roles: []string{"organizer"},
		}},
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal V1 composition: %v", err)
	}
	for _, expected := range []string{`"trust":"trusted"`, `"roles":["organizer"]`, `"optional":true`} {
		if !bytes.Contains(encoded, []byte(expected)) {
			t.Fatalf("composition JSON missing %s: %s", expected, encoded)
		}
	}
}

func TestOpenAPIV1IsOwnedAndReturnedAsACopy(t *testing.T) {
	first := OpenAPIV1()
	if !bytes.Contains(first, []byte(`"openapi"`)) {
		t.Fatalf("OpenAPI document does not contain an openapi declaration: %s", first)
	}

	first[0] ^= 0xff
	second := OpenAPIV1()
	if bytes.Equal(first, second) {
		t.Fatal("OpenAPIV1 returned shared mutable storage")
	}
}

func TestOpenAPIV1DescribesPackHierarchy(t *testing.T) {
	var document struct {
		Paths      map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(OpenAPIV1(), &document); err != nil {
		t.Fatalf("decode OpenAPI: %v", err)
	}
	for _, path := range []string{
		"/v1/computers/{id}",
		"/v1/computers/{id}/packages",
		"/v1/computers/{id}/packages/{packageId}/packets",
		"/v1/computers/{id}/packs",
		"/v1/computers/{id}/packs/{packId}",
		"/v1/computers/{id}/packs/{packId}/packets",
		"/v1/computers/{id}/packets",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("OpenAPI is missing %s", path)
		}
	}
	for _, schema := range []string{"Computer", "Package", "Pack", "Packet", "Relation"} {
		if _, ok := document.Components.Schemas[schema]; !ok {
			t.Errorf("OpenAPI is missing %s schema", schema)
		}
	}
}
