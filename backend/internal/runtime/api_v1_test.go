package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
)

func TestInterfacePluginsKeepLegacyAPIOptional(t *testing.T) {
	store, _ := newRoutingTestStore(t)
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))

	descriptors := server.InterfacePlugins()
	if len(descriptors) != 8 {
		t.Fatalf("unexpected default interfaces: %#v", descriptors)
	}
	found := map[string]struct{}{}
	for _, descriptor := range descriptors {
		found[descriptor.ID] = struct{}{}
	}
	for _, expectedID := range []string{
		"xallet-api-v1",
		"xallet-api-legacy",
		"xallet-api-registry",
		"xallet-api-control",
		"xallet-api-runtime",
		"xallet-api-storage",
		"xallet-api-display",
		"xallet-api-link",
	} {
		if _, ok := found[expectedID]; !ok {
			t.Fatalf("missing default interface %s in %#v", expectedID, descriptors)
		}
	}

	legacy := httptest.NewRecorder()
	server.Routes().ServeHTTP(legacy, httptest.NewRequest(http.MethodGet, "/api/discovery", nil))
	if legacy.Code != http.StatusOK {
		t.Fatalf("legacy discovery: %d %s", legacy.Code, legacy.Body.String())
	}

	server.SetInterfacePlugins(NewV1InterfacePlugin())
	publicOnly := server.Routes()
	legacy = httptest.NewRecorder()
	publicOnly.ServeHTTP(legacy, httptest.NewRequest(http.MethodGet, "/api/discovery", nil))
	if legacy.Code != http.StatusNotFound {
		t.Fatalf("legacy API should not be mounted: %d %s", legacy.Code, legacy.Body.String())
	}
	v1 := httptest.NewRecorder()
	publicOnly.ServeHTTP(v1, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if v1.Code != http.StatusOK {
		t.Fatalf("v1 API should remain mounted: %d %s", v1.Code, v1.Body.String())
	}

	server.SetInterfacePlugins(NewLegacyAPIPlugin(), NewV1InterfacePlugin())
	withoutDisplay := server.Routes()
	display := httptest.NewRecorder()
	withoutDisplay.ServeHTTP(display, httptest.NewRequest(http.MethodGet, "/api/display/capabilities", nil))
	if display.Code != http.StatusNotFound {
		t.Fatalf("display interface should be independently omittable: %d %s", display.Code, display.Body.String())
	}

	server.SetInterfacePlugins(NewLegacyAPIPlugin(), NewV1InterfacePlugin(), NewDisplayInterfacePlugin())
	withoutLink := server.Routes()
	link := httptest.NewRecorder()
	withoutLink.ServeHTTP(link, httptest.NewRequest(http.MethodGet, "/api/link/commands/poll", nil))
	if link.Code != http.StatusNotFound {
		t.Fatalf("Link interface should be independently omittable: %d %s", link.Code, link.Body.String())
	}

	server.SetInterfacePlugins(NewLegacyAPIPlugin(), NewV1InterfacePlugin(), NewDisplayInterfacePlugin(), NewLinkInterfacePlugin())
	withoutRegistry := server.Routes()
	registry := httptest.NewRecorder()
	withoutRegistry.ServeHTTP(registry, httptest.NewRequest(http.MethodGet, "/api/registry/services", nil))
	if registry.Code != http.StatusNotFound {
		t.Fatalf("registry interface should be independently omittable: %d %s", registry.Code, registry.Body.String())
	}

	server.SetInterfacePlugins(NewLegacyAPIPlugin(), NewV1InterfacePlugin(), NewRegistryInterfacePlugin(), NewDisplayInterfacePlugin(), NewLinkInterfacePlugin())
	withoutControlPlane := server.Routes()
	controlPlane := httptest.NewRecorder()
	withoutControlPlane.ServeHTTP(controlPlane, httptest.NewRequest(http.MethodGet, "/api/entity", nil))
	if controlPlane.Code != http.StatusNotFound {
		t.Fatalf("control-plane interface should be independently omittable: %d %s", controlPlane.Code, controlPlane.Body.String())
	}

	server.SetInterfacePlugins(NewLegacyAPIPlugin(), NewV1InterfacePlugin(), NewRegistryInterfacePlugin(), NewControlPlaneInterfacePlugin(), NewDisplayInterfacePlugin(), NewLinkInterfacePlugin())
	withoutRuntime := server.Routes()
	runtime := httptest.NewRecorder()
	withoutRuntime.ServeHTTP(runtime, httptest.NewRequest(http.MethodGet, "/api/loads", nil))
	if runtime.Code != http.StatusNotFound {
		t.Fatalf("runtime interface should be independently omittable: %d %s", runtime.Code, runtime.Body.String())
	}

	server.SetInterfacePlugins(NewLegacyAPIPlugin(), NewV1InterfacePlugin(), NewRegistryInterfacePlugin(), NewControlPlaneInterfacePlugin(), NewRuntimeInterfacePlugin(), NewDisplayInterfacePlugin(), NewLinkInterfacePlugin())
	withoutStorage := server.Routes()
	storage := httptest.NewRecorder()
	withoutStorage.ServeHTTP(storage, httptest.NewRequest(http.MethodGet, "/api/volumes", nil))
	if storage.Code != http.StatusNotFound {
		t.Fatalf("storage interface should be independently omittable: %d %s", storage.Code, storage.Body.String())
	}
}

func TestV1ObservationModeClaimsTheSameComputer(t *testing.T) {
	store, control := newRoutingTestStore(t)
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("observe before ownership: %v", err)
	}
	if inventory.NodeID != identity.NodeID || inventory.EntityID != "" {
		t.Fatalf("unexpected provisional inventory identity: %#v", inventory)
	}
	if _, exists := store.GetNode(identity.NodeID); exists {
		t.Fatal("observation-only mode must not create an Entity Node membership")
	}

	handler := server.Routes()
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(recorder, req)
		return recorder
	}

	response := request(http.MethodGet, "/v1/status", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"ownership":"unowned"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"mode":"observe"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"refresh_computer"`)) {
		t.Fatalf("observation status: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodGet, "/v1/computers", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(identity.NodeID)) || !bytes.Contains(response.Body.Bytes(), []byte(`"ownership":"unowned"`)) || bytes.Contains(response.Body.Bytes(), []byte(`"trustLevel"`)) {
		t.Fatalf("provisional Computer: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodGet, "/v1/activity", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"computer.updated"`)) {
		t.Fatalf("local activity: %d %s", response.Code, response.Body.String())
	}
	localOperation, err := control.CreateOperation("computer.refresh", "computer:"+identity.NodeID)
	if err != nil || localOperation.EntityID != "" {
		t.Fatalf("local observation Operation: %#v err=%v", localOperation, err)
	}
	response = request(http.MethodGet, "/v1/operations/"+localOperation.ID, nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(localOperation.ID)) {
		t.Fatalf("local observation Operation status: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodGet, "/v1/pockets", nil)
	if response.Code != http.StatusConflict || !bytes.Contains(response.Body.Bytes(), []byte(`"ownership_required"`)) {
		t.Fatalf("unowned control guard: %d %s", response.Code, response.Body.String())
	}

	response = request(http.MethodPut, "/v1/entity", ProfileSetupInput{Profile: ProfileInput{DisplayName: "Ada"}, Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada"}})
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(identity.NodeID)) {
		t.Fatalf("claim Computer: %d %s", response.Code, response.Body.String())
	}
	node, exists := store.GetNode(identity.NodeID)
	if !exists || node.EntityID == "" {
		t.Fatalf("claimed Computer did not become an Entity Node: %#v", node)
	}
	claimed, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil || claimed.EntityID != node.EntityID {
		t.Fatalf("claimed inventory: %#v err=%v", claimed, err)
	}
	response = request(http.MethodGet, "/v1/status", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"ownership":"owned"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"mode":"control"`)) {
		t.Fatalf("owned status: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodGet, "/v1/activity", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"computer.updated"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"entity.established"`)) {
		t.Fatalf("preserved activity: %d %s", response.Code, response.Body.String())
	}
}

func TestV1InterfacePluginProvidesProductCollections(t *testing.T) {
	store, control := newRoutingTestStore(t)
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	handler := server.Routes()

	request := func(method, path string, body any) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(recorder, req)
		return recorder
	}
	decode := func(recorder *httptest.ResponseRecorder, output any) {
		t.Helper()
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(envelope.Data, output); err != nil {
			t.Fatal(err)
		}
	}

	response := request(http.MethodGet, "/v1/openapi.json", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"openapi"`)) {
		t.Fatalf("openapi: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodPut, "/v1/entity", ProfileSetupInput{Profile: ProfileInput{DisplayName: "Ada"}, Identity: ProfileIdentityInput{Kind: ProfileIdentityPerson, Label: "Ada's passkey"}})
	if response.Code != http.StatusOK {
		t.Fatalf("create profile: %d %s", response.Code, response.Body.String())
	}
	var setup ProfileSetup
	decode(response, &setup)
	if setup.Entity.ID == "" || setup.Profile.DisplayName != "Ada" || setup.Identity.Kind != ProfileIdentityPerson || setup.Role.Role != ProfileIdentityOwner {
		t.Fatalf("unexpected profile setup: %#v", setup)
	}
	if setup.ComputerRegistration.Status != "ready" || setup.ComputerRegistration.ComputerID == "" {
		t.Fatalf("expected immediate Computer registration: %#v", setup.ComputerRegistration)
	}
	observedAt := time.Now().UTC()
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: setup.ComputerRegistration.ComputerID, EntityID: setup.Entity.ID, ObservedAt: observedAt,
		Computer: Computer{
			Network:                ComputerNetwork{InterfaceCount: 2, Online: true, PrivateNetwork: true},
			OCIResourceObservation: ComputerOCIResourceObservation{NetworkComplete: true, VolumeComplete: true, ObservedAt: observedAt},
			Health:                 ComputerHealth{ManagedNetworkCount: 1, ManagedVolumeCount: 1},
		},
		Packages: []HostRuntimePackage{{ID: packageManagerPackageID("homebrew"), Name: "Homebrew", Roles: []PackageRole{PackageRoleManager}, Capabilities: []string{"package.list", "package.install"}, ObservedAt: observedAt}, {ID: "package:toolchain/python", Name: "Python", Roles: []PackageRole{PackageRoleBuilder}, Version: "Python 3.12.10", InstalledBy: packageManagerPackageID("homebrew"), Capabilities: []string{"runtime.python"}, ObservedAt: observedAt}},
		Packets: []HostRuntimePacket{
			{ID: "packet:network:computer", Kind: "network", Name: "Computer network", Status: "available", Capabilities: []string{"network.online", "network.private"}, Network: &packetprotocol.NetworkSummary{Online: true, PrivateNetwork: true, InterfaceCount: 2}, ObservedByPackageID: localRuntimePackageID, ObservedAt: observedAt},
			{ID: "packet:volume:system", Kind: "volume", Name: "System volume", Status: "available", Capabilities: []string{"storage.local"}, Volume: &packetprotocol.VolumeSummary{Scope: "system", CapacityBytes: 1000, AvailableBytes: 400}, ObservedByPackageID: localRuntimePackageID, ObservedAt: observedAt},
		},
		Installations: []HostRuntimeInstallation{{ID: "package:homebrew/python@3.12", PackageID: packageManagerPackageID("homebrew"), Name: "python@3.12", Version: "3.12.10", Status: "installed", ObservedAt: observedAt}},
		Relations:     []HostRuntimeRelation{{From: "package:homebrew/python@3.12", To: "package:toolchain/python", Kind: "provides", ObservedAt: observedAt}},
	}); err != nil {
		t.Fatal(err)
	}
	persistedInventory, err := control.GetHostRuntimeInventory(setup.ComputerRegistration.ComputerID)
	if err != nil {
		t.Fatal(err)
	}
	if len(persistedInventory.Packets) != 2 {
		t.Fatalf("Packet observations were not persisted: %#v", persistedInventory.Packets)
	}
	response = request(http.MethodGet, "/v1/computers/"+setup.ComputerRegistration.ComputerID, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("computer detail: %d %s", response.Code, response.Body.String())
	}
	var computer V1ComputerDetail
	decode(response, &computer)
	if len(computer.Packages) != 2 {
		t.Fatalf("Computer did not expose Package hierarchy: %#v", computer.Packages)
	}
	var manager V1ComputerPackage
	for _, pkg := range computer.Packages {
		if pkg.ID == packageManagerPackageID("homebrew") {
			manager = pkg
		}
	}
	if len(manager.Installations) != 1 || !slices.Contains(manager.Installations[0].Provides, "package:toolchain/python") {
		t.Fatalf("installation evidence was not nested beneath its Manager Package: %#v", manager)
	}
	if len(computer.Relations) != 1 || computer.Relations[0].From != "package:homebrew/python@3.12" {
		t.Fatalf("Computer did not expose typed relationships: %#v", computer.Relations)
	}
	if manager.ObservedByPackageID == "" || manager.ObservedAt.IsZero() || manager.Installations[0].ObservedByPackageID == "" || computer.Relations[0].ObservedByPackageID == "" {
		t.Fatalf("Computer hierarchy did not expose observation provenance: %#v", computer)
	}
	if len(computer.Packets.Networks.Items) != 1 || computer.Packets.Networks.Items[0].Kind != "network" || computer.Packets.Volumes.Status != "complete" {
		t.Fatalf("Computer did not expose Packet hierarchy: %#v", computer.Packets)
	}
	if computer.Packets.Networks.Items[0].Network == nil || computer.Packets.Networks.Items[0].Network.InterfaceCount != 2 || computer.Packets.Volumes.Items[0].Volume == nil || computer.Packets.Volumes.Items[0].Volume.AvailableBytes != 400 {
		t.Fatalf("Computer did not expose privacy-safe Packet summaries: %#v", computer.Packets)
	}
	server.SetRuntimeComposition(RuntimeComposition{
		APIVersion: "xallet.io/v1", Kind: "RuntimeComposition", ID: "desktop", Configured: true,
		Packages: []CompositionPackageReference{{ID: "xallet.io/package-observer"}},
	}, []PluginManifest{{ID: "xallet.io/package-observer", Name: "Package Observer", Version: "0.1.0", Roles: []PackageRole{PackageRoleOrganizer}, Capabilities: []string{"observe"}, Executable: "/private/path/should-not-be-public"}})
	response = request(http.MethodGet, "/v1/composition", nil)
	if response.Code != http.StatusOK || bytes.Contains(response.Body.Bytes(), []byte("should-not-be-public")) || !bytes.Contains(response.Body.Bytes(), []byte("Package Observer")) {
		t.Fatalf("composition projection leaked or omitted active Package: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodGet, "/v1/entity/security", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"seedConfigured":true`)) {
		t.Fatalf("entity security: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodPost, "/v1/entity/security/actions", httpinterface.V1EntitySecurityActionInput{Action: "export-recovery-kit"})
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"descriptor"`)) || bytes.Contains(response.Body.Bytes(), []byte(`"phrase"`)) {
		t.Fatalf("entity recovery kit: %d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodPost, "/v1/entity/security/actions", httpinterface.V1EntitySecurityActionInput{Action: "begin-passkey-registration", IdentityID: setup.Identity.ID})
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"ceremonyId"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"publicKey"`)) {
		t.Fatalf("begin passkey registration: %d %s", response.Code, response.Body.String())
	}

	response = request(http.MethodPost, "/v1/connections", httpinterface.V1ConnectionInput{Kind: "account", AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "personal", Name: "Personal Telegram", Status: string(AccountActive)})
	if response.Code != http.StatusCreated {
		t.Fatalf("connection: %d %s", response.Code, response.Body.String())
	}
	var connection V1Connection
	decode(response, &connection)
	if connection.Kind != "account" || !strings.HasPrefix(connection.ID, "account:") {
		t.Fatalf("unexpected connection: %#v", connection)
	}

	response = request(http.MethodGet, "/v1/connections", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("connections: %d %s", response.Code, response.Body.String())
	}
	var connectionList []V1Connection
	decode(response, &connectionList)
	if len(connectionList) != 2 || !slices.ContainsFunc(connectionList, func(value V1Connection) bool { return value.ID == connection.ID && value.Name == "Personal Telegram" }) || !slices.ContainsFunc(connectionList, func(value V1Connection) bool { return value.Kind == "computer" }) {
		t.Fatalf("unexpected connections: %#v", connectionList)
	}

	response = request(http.MethodPatch, "/v1/connections/"+connection.ID, httpinterface.V1ConnectionInput{Name: "Private Telegram"})
	if response.Code != http.StatusOK {
		t.Fatalf("patch connection: %d %s", response.Code, response.Body.String())
	}
	decode(response, &connection)
	if connection.Name != "Private Telegram" {
		t.Fatalf("connection patch did not preserve account identity: %#v", connection)
	}

	response = request(http.MethodPost, "/v1/permissions", httpinterface.V1PermissionInput{Kind: "account", Name: "Read messages", AccountLinkID: strings.TrimPrefix(connection.ID, "account:"), EventTypes: []string{"message"}, AllowedFields: []string{"text"}, Approval: string(ApprovalEveryTime)})
	if response.Code != http.StatusCreated {
		t.Fatalf("permission: %d %s", response.Code, response.Body.String())
	}
	var permission V1Permission
	decode(response, &permission)
	if permission.Kind != "policy" || permission.Status != "active" {
		t.Fatalf("unexpected permission: %#v", permission)
	}

	control.audit("entity-v1", "PRIVATE_TEST", "secret-subject", map[string]any{"secret": "must-not-leak"})
	response = request(http.MethodGet, "/v1/activity", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("activity: %d %s", response.Code, response.Body.String())
	}
	if bytes.Contains(response.Body.Bytes(), []byte("must-not-leak")) {
		t.Fatalf("activity leaked audit details: %s", response.Body.String())
	}
	if bytes.Contains(response.Body.Bytes(), []byte("HOST_RUNTIME_INVENTORY_UPDATED")) || !bytes.Contains(response.Body.Bytes(), []byte("This Computer was checked")) {
		t.Fatalf("activity was not normalized for clients: %s", response.Body.String())
	}
	response = request(http.MethodGet, "/v1/capabilities", nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"title"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"nextAction"`)) {
		t.Fatalf("capability guidance: %d %s", response.Code, response.Body.String())
	}
	capabilityID := "package:" + packageManagerPackageID("homebrew") + ":" + setup.ComputerRegistration.ComputerID
	response = request(http.MethodGet, "/v1/capabilities/explain?id="+url.QueryEscape(capabilityID), nil)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"reasons"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"resolution"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"kind":"manager"`)) || !bytes.Contains(response.Body.Bytes(), []byte("Package was observed on this Computer")) {
		t.Fatalf("capability explanation: %d %s", response.Code, response.Body.String())
	}

	op, err := control.CreateOperation("test", "connection:"+connection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpdateOperation(op.ID, OperationCompleted, "done", map[string]any{"safe": true}); err != nil {
		t.Fatal(err)
	}
	response = request(http.MethodGet, "/v1/operations/"+op.ID, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("operation: %d %s", response.Code, response.Body.String())
	}
	var result Operation
	decode(response, &result)
	if result.Status != OperationCompleted || result.Result["safe"] != true {
		t.Fatalf("unexpected operation: %#v", result)
	}
}

func TestV1InterfacePluginOwnsPocketAndLoadRoutes(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-workload", DisplayName: "Workload Test"}); err != nil {
		t.Fatal(err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	handler := server.Routes()
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(recorder, req)
		return recorder
	}
	decode := func(recorder *httptest.ResponseRecorder, output any) {
		t.Helper()
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(envelope.Data, output); err != nil {
			t.Fatal(err)
		}
	}

	response := request(http.MethodPost, "/v1/pockets", PocketInput{
		Name:  "Development",
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemWorker, Name: "Worker", DesiredStatus: string(StatusStopped)}},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create Pocket: %d %s", response.Code, response.Body.String())
	}
	var pocket httpinterface.V1Pocket
	decode(response, &pocket)
	if pocket.PocketID == "" || pocket.Name != "Development" || len(pocket.Items) != 1 || pocket.Health.Status != string(PocketItemHealthStopped) {
		t.Fatalf("unexpected Pocket projection: %#v", pocket)
	}

	response = request(http.MethodGet, "/v1/pockets/"+pocket.PocketID, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("read Pocket: %d %s", response.Code, response.Body.String())
	}
	decode(response, &pocket)
	if pocket.PocketID == "" || len(pocket.Items) != 1 || pocket.Health.PocketID != pocket.PocketID {
		t.Fatalf("Pocket projection did not preserve Items: %#v", pocket)
	}

	response = request(http.MethodGet, "/v1/loads", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("list Loads: %d %s", response.Code, response.Body.String())
	}
	var loads []Load
	decode(response, &loads)
	if len(loads) != 1 || loads[0].PocketID != pocket.PocketID {
		t.Fatalf("unexpected Load projection: %#v", loads)
	}

	response = request(http.MethodPost, "/v1/pockets/"+pocket.PocketID+"/actions", httpinterface.V1ActionInput{Action: "start"})
	if response.Code != http.StatusAccepted {
		t.Fatalf("Pocket action: %d %s", response.Code, response.Body.String())
	}
	var operation Operation
	decode(response, &operation)
	if operation.ID == "" || operation.Kind != "pocket.start" {
		t.Fatalf("unexpected Pocket operation: %#v", operation)
	}
}

func TestOperationsPersistAcrossControlPlaneRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	control := store.ControlPlane()
	if _, err = control.PutEntity(EntityInput{ID: "entity-v1", DisplayName: "My Xallet"}); err != nil {
		t.Fatal(err)
	}
	op, err := control.CreateOperation("load.start", "load:one")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpdateOperation(op.ID, OperationBlocked, "approval needed", nil); err != nil {
		t.Fatal(err)
	}
	if err = control.Close(); err != nil {
		t.Fatal(err)
	}

	restored, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.ControlPlane().Close() })
	value, err := restored.ControlPlane().GetOperation(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if value.Status != OperationBlocked || value.Message != "approval needed" || value.CompletedAt == nil {
		t.Fatalf("unexpected restored operation: %#v", value)
	}
}
