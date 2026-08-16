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
  organizer:
    plugin:
      source: xallet.io/terraform
      version: ^0.1.0
    cwd: infra/customer-support
  items:
    - id: support-api
      kind: container
      source: support-api
      desiredStatus: running
`))
	if err != nil {
		t.Fatalf("parse Pocket YAML: %v", err)
	}
	if input.Name != "customer-support" {
		t.Fatalf("unexpected name %q", input.Name)
	}
	if input.Organizer == nil || input.Organizer.Plugin == nil || input.Organizer.Plugin.Source != "xallet.io/terraform" {
		t.Fatalf("unexpected organizer: %#v", input.Organizer)
	}
	if len(input.Items) != 1 || input.Items[0].ID != "support-api" || input.Items[0].Kind != PocketItemContainer {
		t.Fatalf("unexpected items: %#v", input.Items)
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
