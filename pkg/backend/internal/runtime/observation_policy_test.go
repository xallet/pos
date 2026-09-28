package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrustedObservationRequiresGrantForDetailedRecords(t *testing.T) {
	store, control := newRoutingTestStore(t)
	entity, err := control.PutEntity(EntityInput{ID: "entity-observation-trust", DisplayName: "Observation Trust"})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: identity.NodeID, EntityID: entity.ID, NodeKind: NodeKindHost, PeerRole: PeerRoleMain, TrustLevel: NodeTrustTrusted, PublicKey: identity.PublicKey}); err != nil {
		t.Fatal(err)
	}
	trustedPackage := "xallet.io/trusted-observer"
	control.SetObservationPackagePolicies(RuntimeComposition{Configured: true, ID: "trusted"}, []PluginManifest{{ID: trustedPackage, Trust: PackageTrustTrusted}})
	now := time.Now().UTC()
	inventory := HostRuntimeInventory{
		Schema: "xallet.runtime.inventory.v1", NodeID: identity.NodeID, EntityID: entity.ID, ObservedAt: now,
		Packages:      []HostRuntimePackage{{ID: "package:manager/homebrew", Name: "Homebrew", Roles: []PackageRole{PackageRoleManager}, ObservedByPackageID: trustedPackage, ObservedAt: now}},
		Installations: []HostRuntimeInstallation{{ID: "package:homebrew/jq", PackageID: "package:manager/homebrew", Name: "jq", Status: "installed", ObservedByPackageID: trustedPackage, ObservedAt: now}},
		Relations:     []HostRuntimeRelation{{From: "package:manager/homebrew", To: "package:homebrew/jq", Kind: packageRelationProvides, ObservedByPackageID: trustedPackage, ObservedAt: now}},
	}
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	stored, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Packages) != 1 || len(stored.Installations) != 0 || len(stored.Relations) != 0 {
		t.Fatalf("trusted Package published details without a grant: %+v", stored)
	}

	if _, err := control.UpsertObservationGrant(ObservationGrantInput{PackageID: trustedPackage, NodeID: identity.NodeID}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	stored, err = control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Installations) != 1 || len(stored.Relations) != 1 {
		t.Fatalf("granted trusted Package details were not published: %+v", stored)
	}
}

func TestObservationGrantEndpointRecordsApprovedOperation(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-observation-api", DisplayName: "Observation API"}); err != nil {
		t.Fatal(err)
	}
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	body, err := json.Marshal(ObservationGrantInput{PackageID: "xallet.io/trusted-observer"})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPut, "/api/registry/observation-grants", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("observation grant update failed with %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Operation Operation        `json:"operation"`
		Grant     ObservationGrant `json:"grant"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Operation.Status != OperationCompleted || payload.Grant.PackageID != "xallet.io/trusted-observer" || !payload.Grant.Enabled || !payload.Grant.AllowDetails {
		t.Fatalf("unexpected observation grant response: %+v", payload)
	}
}

func TestUntrustedObservationIsStoredOutsidePublicComputerGraph(t *testing.T) {
	store, control := newRoutingTestStore(t)
	entity, err := control.PutEntity(EntityInput{ID: "entity-observation-external", DisplayName: "External Observation"})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: identity.NodeID, EntityID: entity.ID, NodeKind: NodeKindHost, PeerRole: PeerRoleMain, TrustLevel: NodeTrustTrusted, PublicKey: identity.PublicKey}); err != nil {
		t.Fatal(err)
	}
	untrustedPackage := "xallet.io/untrusted-observer"
	control.SetObservationPackagePolicies(RuntimeComposition{Configured: true, ID: "external"}, []PluginManifest{{ID: untrustedPackage, Trust: PackageTrustUntrusted}})
	now := time.Now().UTC()
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		Schema: "xallet.runtime.inventory.v1", NodeID: identity.NodeID, EntityID: entity.ID, ObservedAt: now,
		Packages: []HostRuntimePackage{{ID: "package:manager/foreign", Name: "Foreign", Roles: []PackageRole{PackageRoleManager}, ObservedByPackageID: untrustedPackage, ObservedAt: now}},
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Packages) != 0 {
		t.Fatalf("untrusted observation entered public Computer graph: %+v", stored.Packages)
	}
	external, err := control.ListExternalRuntimeObservations()
	if err != nil {
		t.Fatal(err)
	}
	if len(external) != 1 || external[0].SourcePackageID != untrustedPackage || !strings.Contains(string(external[0].Payload), "package:manager/foreign") {
		t.Fatalf("untrusted observation was not isolated: %+v", external)
	}
	var payload externalRuntimeObservationPayload
	if err := json.Unmarshal(external[0].Payload, &payload); err != nil || len(payload.Packages) != 1 {
		t.Fatalf("external observation payload is not normalized: err=%v payload=%+v", err, payload)
	}
}
