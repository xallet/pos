package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestRepositoryPocketDefinitionsUseCanonicalItemKinds(t *testing.T) {
	_, filename, _, ok := goruntime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	definitions, err := filepath.Glob(filepath.Join(filepath.Dir(filename), "..", "..", "..", "example", "*.xallet.yaml"))
	if err != nil || len(definitions) == 0 {
		t.Fatalf("find Pocket definitions: paths=%v err=%v", definitions, err)
	}
	for _, path := range definitions {
		t.Run(filepath.Base(path), func(t *testing.T) {
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			input, err := ParsePocketYAML(body)
			if err != nil {
				t.Fatalf("parse repository Pocket definition: %v", err)
			}
			items, err := normalizePocketItems(input.Items, nil)
			if err != nil {
				t.Fatalf("normalize repository Pocket definition: %v", err)
			}
			for _, item := range items {
				switch item.Kind {
				case PocketItemNetwork, PocketItemStorage, PocketItemDisplay, PocketItemWorker, PocketItemContainer, PocketItemVirtualizer, PocketItemOrganizer:
				default:
					t.Fatalf("Item %q uses non-canonical kind %q", item.ID, item.Kind)
				}
			}
		})
	}
}

func TestParsePocketYAMLUsesVersionedResourceEnvelope(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: customer-support
spec:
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
	if len(input.Items) != 2 || input.Items[0].ID != "terraform" || input.Items[0].Kind != PocketItemOrganizer || input.Items[1].ID != "support-api" || input.Items[1].Kind != PocketItemContainer || input.Items[1].Organizer != "terraform" {
		t.Fatalf("unexpected items: %#v", input.Items)
	}
}

func TestParsePocketYAMLRejectsLegacySetup(t *testing.T) {
	_, err := ParsePocketYAML([]byte(`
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
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected legacy Pocket setup to be rejected, got %v", err)
	}
}

func TestCoreItemsAreReferencedByItemUses(t *testing.T) {
	input, err := ParsePocketYAML([]byte(`
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: jangolova-browser-workspace
spec:
  items:
    - id: private
      group: core
      kind: network
      mode: private
    - id: browser-profile
      group: core
      kind: storage
      class: local-durable
      lifecycle: retain
    - id: desktop
      group: core
      kind: display
      placement: oci-x11
      viewer: authenticated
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
	if len(pocket.Items) != 5 || pocket.Items[0].Group != PocketItemGroupCore || pocket.Items[0].Materialization != PocketItemMaterializesState || pocket.Items[3].Uses.Display != "desktop" {
		t.Fatalf("unexpected normalized Core Items: %#v", pocket)
	}
	if got := pocket.Items[3].Mounts; len(got) != 1 || got[0].Volume != "browser-profile" || got[0].Target != "/data/browser-profile" {
		t.Fatalf("storage use was not lowered to a logical mount: %#v", got)
	}
	if got := pocket.Items[4].Connects; len(got) != 1 || got[0].Item != "browser" || got[0].Endpoint != "cdp" || got[0].Engine["adapter"] != "playwright" {
		t.Fatalf("unexpected Item connection: %#v", got)
	}
}

func TestCoreItemsMaterializeStateNotLoads(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{ID: "550e8400-e29b-41d4-a716-446655440099", Items: []PocketItemInput{{ID: "private", Group: PocketItemGroupCore, Kind: PocketItemNetwork, Mode: "private"}}})
	if err != nil {
		t.Fatalf("store Core Item: %v", err)
	}
	if len(pocket.LoadIDs) != 0 || pocket.Items[0].Materialization != PocketItemMaterializesState {
		t.Fatalf("Core Item should not materialize a Load: %+v", pocket)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatalf("reconcile Core Item: %v", err)
	}
	updated, _ := store.GetPocketRecord(pocket.PocketID)
	if updated.Items[0].State == nil || updated.Items[0].State.Status != "ready" {
		t.Fatalf("expected ready Core Item State: %+v", updated.Items[0])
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
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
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
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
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
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	for _, body := range []string{
		`{"name":"legacy-package","items":[{"id":"ffmpeg","kind":"package"}]}`,
		`{"name":"legacy-process","items":[{"id":"worker","kind":"process"}]}`,
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/pockets", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.Routes().ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "unsupported") {
			t.Fatalf("expected legacy Item rejection, got %d: %s", response.Code, response.Body.String())
		}
	}
}

func TestServerRejectsLegacyPocketSetupJSON(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	request := httptest.NewRequest(http.MethodPost, "/api/pockets", strings.NewReader(`{"name":"legacy-setup","setup":{"managers":[{"id":"homebrew"}]}}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "unknown field") {
		t.Fatalf("expected legacy setup rejection, got %d: %s", response.Code, response.Body.String())
	}
}
