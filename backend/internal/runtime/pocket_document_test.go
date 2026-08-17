package runtime

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestParsePocketYAMLUsesVersionedResourceEnvelope(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: customer-support
spec:
  setup:
    managers:
      - id: homebrew
        packages:
          - ffmpeg
  items:
    - id: terraform
      kind: organizer
      plugin:
        source: xallet.io/terraform
        version: ^0.1.0
      cwd: infra/customer-support
    - id: support-api
      kind: container
      source: support-api
      organizer: terraform
      desiredStatus: running
`))
	if err != nil {
		t.Fatalf("parse Pocket YAML: %v", err)
	}
	if input.Name != "customer-support" {
		t.Fatalf("unexpected name %q", input.Name)
	}
	if input.Setup == nil || len(input.Setup.Managers) != 1 || input.Setup.Managers[0].ID != "homebrew" || input.Setup.Managers[0].Packages[0].Name != "ffmpeg" {
		t.Fatalf("unexpected Pocket setup: %#v", input.Setup)
	}
	if len(input.Items) != 2 || input.Items[0].ID != "terraform" || input.Items[0].Kind != PocketItemOrganizer || input.Items[1].ID != "support-api" || input.Items[1].Kind != PocketItemContainer || input.Items[1].Organizer != "terraform" {
		t.Fatalf("unexpected items: %#v", input.Items)
	}
}

func TestParsePocketYAMLSupportsShellBootstrapManager(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: local-bootstrap
spec:
  setup:
    managers:
      - id: shell
        packages:
          - name: Homebrew
            binary: brew
            approval: approved
            install:
              command: /bin/bash
              args: ["-lc", "install-homebrew"]
`))
	if err != nil {
		t.Fatalf("parse shell setup: %v", err)
	}
	pkg := input.Setup.Managers[0].Packages[0]
	if pkg.Install == nil || pkg.Install.Command != "/bin/bash" || strings.Join(pkg.Install.Args, "|") != "-lc|install-homebrew" {
		t.Fatalf("unexpected shell bootstrap package: %#v", pkg)
	}
}

func TestPocketCoreIsReferencedByItemUses(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: jangolova-browser-workspace
spec:
  core:
    - id: private
      kind: network
      mode: private
    - id: browser-profile
      kind: storage
      class: local-durable
      lifecycle: retain
    - id: desktop
      kind: display
      placement: oci-x11
      viewer: authenticated
  items:
    - id: browser
      kind: container
      source: xallet.chromium-target.oci
      desiredStatus: running
      uses:
        network: private
        storage:
          - ref: browser-profile
            mount: /data/browser-profile
        display: desktop
    - id: jangolova
      kind: container
      source: jangolova.engine-provider.oci
      desiredStatus: running
      uses:
        network: private
      connects:
        - item: browser
          endpoint: cdp
          engine:
            adapter: playwright
`))
	if err != nil {
		t.Fatalf("parse Pocket Core YAML: %v", err)
	}
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(input)
	if err != nil {
		t.Fatalf("store Pocket Core YAML: %v", err)
	}
	if len(pocket.Core) != 3 || pocket.Core[0].Kind != PocketCoreNetwork || pocket.Items[0].Uses.Display != "desktop" {
		t.Fatalf("unexpected normalized Pocket Core: %#v", pocket)
	}
	if got := pocket.Items[0].Mounts; len(got) != 1 || got[0].Volume != "browser-profile" || got[0].Target != "/data/browser-profile" {
		t.Fatalf("storage use was not lowered to a logical mount: %#v", got)
	}
	if got := pocket.Items[1].Connects; len(got) != 1 || got[0].Item != "browser" || got[0].Endpoint != "cdp" || got[0].Engine["adapter"] != "playwright" {
		t.Fatalf("unexpected Item connection: %#v", got)
	}
}

func TestParsePocketYAMLRejectsUnknownFieldsAndInvalidVersion(t *testing.T) {
	_, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: customer-support
spec:
  unsupported: true
`))
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected unknown-field error, got %v", err)
	}

	_, err = ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1
kind: Pocket
metadata:
  name: customer-support
spec: {}
`))
	if err == nil || !strings.Contains(err.Error(), "unsupported Pocket apiVersion") {
		t.Fatalf("expected API-version error, got %v", err)
	}
}

func TestServerCreatesPocketFromYAMLResource(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	request := httptest.NewRequest(http.MethodPost, "/api/pockets", strings.NewReader(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: customer-support
spec:
  items:
    - id: support-api
      kind: container
      source: support-api
      desiredStatus: running
`))
	request.Header.Set("Content-Type", "application/yaml")
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", response.Code, response.Body.String())
	}
	views := store.ListPocketViews("")
	if len(views) != 1 || views[0].Name != "customer-support" || len(views[0].Items) != 1 {
		t.Fatalf("unexpected stored Pocket: %#v", views)
	}
}

func TestServerRejectsMismatchedPocketYAMLMetadataID(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	pocketID := uuid.NewString()
	request := httptest.NewRequest(http.MethodPut, "/api/pockets/"+pocketID, strings.NewReader(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  id: 00000000-0000-0000-0000-000000000001
  name: customer-support
spec: {}
`))
	request.Header.Set("Content-Type", "application/yaml")
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "metadata.id") {
		t.Fatalf("expected metadata ID mismatch rejection, got %d: %s", response.Code, response.Body.String())
	}
}

func TestServerRejectsLegacyPackageAndProcessItems(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	for _, body := range []string{
		`{"name":"legacy-package","items":[{"id":"ffmpeg","kind":"package"}]}`,
		`{"name":"legacy-process","items":[{"id":"worker","kind":"process"}]}`,
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/pockets", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.Routes().ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "layers, containers, virtualizers, or organizers") {
			t.Fatalf("expected legacy Item rejection, got %d: %s", response.Code, response.Body.String())
		}
	}
}
