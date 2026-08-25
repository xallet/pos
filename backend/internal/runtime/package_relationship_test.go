package runtime

import (
	"strings"
	"testing"

	packageprotocol "github.com/akive/xallet/backend/protocol"
)

func TestPluginManifestValidatesAndRetainsPackageRelationships(t *testing.T) {
	manifest, err := parsePluginManifest([]byte(`
id: xallet.worker.site
version: 1.0.0
protocol: xallet.plugin.v1
roles: [worker]
kinds: [worker]
capabilities: [observe]
relationships:
  - kind: requires
    target: xallet.builder.node
  - kind: uses
    target: container:site
`), "relationship-test")
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Relationships) != 2 || manifest.Relationships[0].Kind != packageprotocol.RelationshipRequires || manifest.Relationships[1].Target != "container:site" {
		t.Fatalf("manifest relationships were not retained: %+v", manifest.Relationships)
	}
}

func TestPluginManifestRejectsDuplicatePackageRelationships(t *testing.T) {
	_, err := parsePluginManifest([]byte(`
id: xallet.worker.site
version: 1.0.0
protocol: xallet.plugin.v1
roles: [worker]
kinds: [worker]
capabilities: [observe]
relationships:
  - kind: observes
    target: package:browser
  - kind: observes
    target: package:browser
`), "relationship-test")
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("duplicate relationship error = %v", err)
	}
}
