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
