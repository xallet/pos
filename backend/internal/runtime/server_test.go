package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls []string
}

func (f *fakeRunner) Run(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return []byte("ok"), nil
}

func TestServerListsCatalogAndStartsWorkload(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	runner := &fakeRunner{}
	supervisor := NewSupervisor(root, HostDesktop, store, runner)
	server := NewServer(HostDesktop, catalog, store, supervisor)

	req := httptest.NewRequest(http.MethodGet, "/api/catalog?host=desktop", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected catalog status 200, got %d", res.Code)
	}

	var catalogResponse []Manifest
	if err := json.NewDecoder(res.Body).Decode(&catalogResponse); err != nil {
		t.Fatalf("decode catalog response: %v", err)
	}
	if len(catalogResponse) == 0 {
		t.Fatal("expected desktop catalog entries")
	}

	req = httptest.NewRequest(http.MethodPost, "/api/workloads/telegram-headless/start", bytes.NewReader(nil))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected start status 200, got %d: %s", res.Code, res.Body.String())
	}
	if len(runner.calls) != 1 {
		t.Fatalf("expected one runner call, got %d", len(runner.calls))
	}
	want := "docker compose -f docker-compose.yml up -d telegram-bot"
	if runner.calls[0] != want {
		t.Fatalf("unexpected runner call\nwant: %s\n got: %s", want, runner.calls[0])
	}

	state, ok := store.Get("telegram-headless")
	if !ok {
		t.Fatal("missing telegram state")
	}
	if state.Status != StatusRunning {
		t.Fatalf("expected telegram running, got %s", state.Status)
	}
}

func TestUnsupportedHostStartReturnsBadGateway(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostWebExtension, catalog)
	server := NewServer(
		HostWebExtension,
		catalog,
		store,
		NewSupervisor(root, HostWebExtension, store, &fakeRunner{}),
	)

	req := httptest.NewRequest(http.MethodPost, "/api/workloads/whatsapp-headless/start", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadGateway {
		t.Fatalf("expected unsupported workload to return 502, got %d", res.Code)
	}
}

func TestServerListsDynamicRegistryHosts(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodGet, "/api/hosts", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected hosts status 200, got %d", res.Code)
	}

	var payload struct {
		Active HostKind   `json:"active"`
		Hosts  []HostKind `json:"hosts"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatalf("decode hosts response: %v", err)
	}
	if !containsHost(payload.Hosts, HostKind("render")) {
		t.Fatalf("expected dynamic render host in %v", payload.Hosts)
	}
	if containsHost(payload.Hosts, HostKind("vercel")) {
		t.Fatalf("did not expect hardcoded vercel host in %v", payload.Hosts)
	}
}

func TestServerIngestsAndListsAdapterEvents(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	payload := strings.NewReader(`{
		"provider": "telegram",
		"providerAccountId": "bot:local",
		"channelId": "chat-123",
		"channelName": "Family",
		"senderId": "user-42",
		"senderName": "Ada",
		"text": "hello from telegram",
		"payload": {"messageId": "msg-1"}
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/adapters/telegram-headless/events", payload)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusCreated {
		t.Fatalf("expected ingest status 201, got %d: %s", res.Code, res.Body.String())
	}

	var event ChannelEvent
	if err := json.NewDecoder(res.Body).Decode(&event); err != nil {
		t.Fatalf("decode event response: %v", err)
	}
	if event.AdapterID != "telegram-headless" {
		t.Fatalf("expected adapter telegram-headless, got %s", event.AdapterID)
	}
	if event.Provider != "telegram" {
		t.Fatalf("expected provider telegram, got %s", event.Provider)
	}
	if event.EventType != "message" {
		t.Fatalf("expected default event type message, got %s", event.EventType)
	}
	if event.Text != "hello from telegram" {
		t.Fatalf("unexpected event text: %s", event.Text)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/events?limit=10", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected list status 200, got %d: %s", res.Code, res.Body.String())
	}

	var list struct {
		Events []ChannelEvent `json:"events"`
	}
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		t.Fatalf("decode events list: %v", err)
	}
	if len(list.Events) != 1 {
		t.Fatalf("expected one event, got %d", len(list.Events))
	}
	if list.Events[0].ID != event.ID {
		t.Fatalf("expected listed event %s, got %s", event.ID, list.Events[0].ID)
	}
}

func TestServerRejectsEventWithoutAdapter(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(`{"provider":"telegram"}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", res.Code)
	}
}

func TestServerRegistersAndListsNodes(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	payload := strings.NewReader(`{
		"nodeId": "chrome-peer-1",
		"entityId": "entity-ada",
		"role": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs", "page.capture", "policy.index", "link.outbox"],
		"publicKey": "test-public-key",
		"trustLevel": "paired",
		"syncCursor": "evt-10"
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/nodes", payload)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusCreated {
		t.Fatalf("expected node register status 201, got %d: %s", res.Code, res.Body.String())
	}

	var node NodeRecord
	if err := json.NewDecoder(res.Body).Decode(&node); err != nil {
		t.Fatalf("decode node response: %v", err)
	}
	if node.NodeID != "chrome-peer-1" {
		t.Fatalf("expected node id chrome-peer-1, got %s", node.NodeID)
	}
	if node.EntityID != "entity-ada" {
		t.Fatalf("expected entity entity-ada, got %s", node.EntityID)
	}
	if node.Role != NodeRoleLink {
		t.Fatalf("expected link role, got %s", node.Role)
	}
	if node.Placement != NodePlacementDevice {
		t.Fatalf("expected device placement, got %s", node.Placement)
	}
	if node.TrustLevel != NodeTrustPaired {
		t.Fatalf("expected paired trust, got %s", node.TrustLevel)
	}
	if len(node.Capabilities) != 5 {
		t.Fatalf("expected five capabilities, got %d", len(node.Capabilities))
	}

	req = httptest.NewRequest(http.MethodGet, "/api/nodes/chrome-peer-1", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected get node status 200, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/nodes", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected list nodes status 200, got %d: %s", res.Code, res.Body.String())
	}

	var list struct {
		Nodes []NodeRecord `json:"nodes"`
	}
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		t.Fatalf("decode node list: %v", err)
	}
	if len(list.Nodes) != 1 {
		t.Fatalf("expected one node, got %d", len(list.Nodes))
	}
	if list.Nodes[0].NodeID != "chrome-peer-1" {
		t.Fatalf("expected listed node chrome-peer-1, got %s", list.Nodes[0].NodeID)
	}
}

func TestServerListsNodeControlEventsWithCursor(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"nodeId": "chrome-peer-1",
		"entityId": "entity-ada",
		"role": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected node register status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected sync events status 200, got %d: %s", res.Code, res.Body.String())
	}

	var firstPage struct {
		Events     []ControlEvent `json:"events"`
		NextCursor string         `json:"nextCursor"`
	}
	if err := json.NewDecoder(res.Body).Decode(&firstPage); err != nil {
		t.Fatalf("decode sync event list: %v", err)
	}
	if len(firstPage.Events) != 1 {
		t.Fatalf("expected one control event, got %d", len(firstPage.Events))
	}
	if firstPage.Events[0].Kind != ControlEventNodeRegistered {
		t.Fatalf("expected NODE_REGISTERED, got %s", firstPage.Events[0].Kind)
	}
	if firstPage.Events[0].EntityID != "entity-ada" {
		t.Fatalf("expected entity entity-ada, got %s", firstPage.Events[0].EntityID)
	}
	if firstPage.NextCursor != firstPage.Events[0].ID {
		t.Fatalf("expected next cursor %s, got %s", firstPage.Events[0].ID, firstPage.NextCursor)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/nodes/chrome-peer-1", strings.NewReader(`{
		"entityId": "entity-ada",
		"role": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs", "page.capture", "policy.index", "link.outbox"],
		"trustLevel": "paired",
		"syncCursor": "`+firstPage.NextCursor+`"
	}`))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected node update status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events?after="+firstPage.NextCursor, nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected sync cursor status 200, got %d: %s", res.Code, res.Body.String())
	}

	var secondPage struct {
		Events []ControlEvent `json:"events"`
	}
	if err := json.NewDecoder(res.Body).Decode(&secondPage); err != nil {
		t.Fatalf("decode sync cursor list: %v", err)
	}
	if len(secondPage.Events) != 1 {
		t.Fatalf("expected one event after cursor, got %d", len(secondPage.Events))
	}
	if secondPage.Events[0].Kind != ControlEventNodeSeen {
		t.Fatalf("expected NODE_SEEN, got %s", secondPage.Events[0].Kind)
	}
	if secondPage.Events[0].ID == firstPage.Events[0].ID {
		t.Fatalf("expected distinct event id after cursor, got %s", secondPage.Events[0].ID)
	}
}

func TestPersistentStoreRestoresNodesAndControlEvents(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "nested", "state.json")

	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"nodeId": "chrome-peer-1",
		"entityId": "entity-ada",
		"role": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected node register status 201, got %d: %s", res.Code, res.Body.String())
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("expected state file at %s: %v", statePath, err)
	}

	restoredStore, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	restoredServer := NewServer(HostDesktop, catalog, restoredStore, NewSupervisor(root, HostDesktop, restoredStore, &fakeRunner{}))

	req = httptest.NewRequest(http.MethodGet, "/api/nodes/chrome-peer-1", nil)
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected restored node status 200, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events", nil)
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected restored sync events status 200, got %d: %s", res.Code, res.Body.String())
	}

	var firstPage struct {
		Events     []ControlEvent `json:"events"`
		NextCursor string         `json:"nextCursor"`
	}
	if err := json.NewDecoder(res.Body).Decode(&firstPage); err != nil {
		t.Fatalf("decode restored sync events: %v", err)
	}
	if len(firstPage.Events) != 1 {
		t.Fatalf("expected one restored sync event, got %d", len(firstPage.Events))
	}
	if firstPage.Events[0].ID != "ctl_000000000001" {
		t.Fatalf("expected first control event id ctl_000000000001, got %s", firstPage.Events[0].ID)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/nodes/chrome-peer-1", strings.NewReader(`{
		"entityId": "entity-ada",
		"role": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs", "page.capture", "policy.index", "link.outbox"],
		"trustLevel": "paired"
	}`))
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected restored node update status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events?after="+firstPage.NextCursor, nil)
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected post-restore sync status 200, got %d: %s", res.Code, res.Body.String())
	}

	var secondPage struct {
		Events []ControlEvent `json:"events"`
	}
	if err := json.NewDecoder(res.Body).Decode(&secondPage); err != nil {
		t.Fatalf("decode post-restore sync events: %v", err)
	}
	if len(secondPage.Events) != 1 {
		t.Fatalf("expected one post-restore sync event, got %d", len(secondPage.Events))
	}
	if secondPage.Events[0].ID != "ctl_000000000002" {
		t.Fatalf("expected second control event id ctl_000000000002, got %s", secondPage.Events[0].ID)
	}
	if secondPage.Events[0].Kind != ControlEventNodeSeen {
		t.Fatalf("expected restored update to emit NODE_SEEN, got %s", secondPage.Events[0].Kind)
	}
}

func TestPersistentStoreRejectsCorruptState(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(statePath, []byte(`{"version":`), 0o644); err != nil {
		t.Fatalf("write corrupt state: %v", err)
	}

	_, err = NewPersistentStore(HostDesktop, catalog, statePath)
	if err == nil {
		t.Fatal("expected corrupt state to fail")
	}
	if !strings.Contains(err.Error(), "decode xallet runtime state") {
		t.Fatalf("expected decode error, got %v", err)
	}
}

func TestPersistentStoreNormalizesLegacyNodeRoleAndPlacement(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	legacyState := `{
		"version": 1,
		"syncSeq": 1,
		"nodes": [{
			"nodeId": "legacy-chrome",
			"entityId": "entity-ada",
			"role": "peer",
			"placement": "browser",
			"platform": "chrome",
			"capabilities": ["browser.context"],
			"trustLevel": "trusted",
			"lastSeen": "2026-07-13T00:00:00Z",
			"registeredAt": "2026-07-13T00:00:00Z",
			"updatedAt": "2026-07-13T00:00:00Z"
		}],
		"controlEvents": [{
			"id": "ctl_000000000001",
			"entityId": "entity-ada",
			"nodeId": "legacy-chrome",
			"kind": "NODE_REGISTERED",
			"payload": {
				"role": "peer",
				"placement": "browser",
				"platform": "chrome",
				"capabilities": ["browser.context"]
			},
			"occurredAt": "2026-07-13T00:00:00Z"
		}]
	}`
	if err := os.WriteFile(statePath, []byte(legacyState), 0o644); err != nil {
		t.Fatalf("write legacy state: %v", err)
	}

	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore legacy persistent store: %v", err)
	}

	node, ok := store.GetNode("legacy-chrome")
	if !ok {
		t.Fatal("expected legacy node to restore")
	}
	if node.Role != NodeRoleLink {
		t.Fatalf("expected legacy role to normalize to link, got %s", node.Role)
	}
	if node.Placement != NodePlacementDevice {
		t.Fatalf("expected legacy browser placement to normalize to device, got %s", node.Placement)
	}

	events := store.ListControlEvents("", 10)
	if len(events) != 1 {
		t.Fatalf("expected one restored control event, got %d", len(events))
	}
	if events[0].Payload["role"] != NodeRoleLink {
		t.Fatalf("expected legacy control event role to normalize to link, got %v", events[0].Payload["role"])
	}
	if events[0].Payload["placement"] != NodePlacementDevice {
		t.Fatalf("expected legacy control event placement to normalize to device, got %v", events[0].Payload["placement"])
	}
}

func TestServerAcceptsNodeRoles(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	tests := []struct {
		name         string
		nodeID       string
		role         NodeRole
		placement    NodePlacement
		platform     string
		capabilities string
	}{
		{
			name:         "host",
			nodeID:       "macos-host-1",
			role:         NodeRoleHost,
			placement:    NodePlacementDevice,
			platform:     "macos",
			capabilities: `"xallet.runtime", "workload.supervision"`,
		},
		{
			name:         "link",
			nodeID:       "chrome-link-1",
			role:         NodeRoleLink,
			placement:    NodePlacementDevice,
			platform:     "chrome",
			capabilities: `"browser.context", "link.outbox"`,
		},
		{
			name:         "sync",
			nodeID:       "provider-sync-1",
			role:         NodeRoleSync,
			placement:    NodePlacementRemote,
			platform:     "sync-provider",
			capabilities: `"sync.storeForward", "sync.deliveryRetry"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
				"nodeId": "`+test.nodeID+`",
				"entityId": "entity-ada",
				"role": "`+string(test.role)+`",
				"placement": "`+string(test.placement)+`",
				"platform": "`+test.platform+`",
				"capabilities": [`+test.capabilities+`],
				"trustLevel": "paired"
			}`))
			res := httptest.NewRecorder()
			server.Routes().ServeHTTP(res, req)

			if res.Code != http.StatusCreated {
				t.Fatalf("expected %s node status 201, got %d: %s", test.role, res.Code, res.Body.String())
			}

			var node NodeRecord
			if err := json.NewDecoder(res.Body).Decode(&node); err != nil {
				t.Fatalf("decode %s node response: %v", test.role, err)
			}
			if node.Role != test.role {
				t.Fatalf("expected role %s, got %s", test.role, node.Role)
			}
			if node.Placement != test.placement {
				t.Fatalf("expected placement %s, got %s", test.placement, node.Placement)
			}
		})
	}
}

func TestServerRejectsInvalidNode(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"entityId": "entity-ada",
		"role": "host",
		"placement": "device",
		"platform": "chrome",
		"trustLevel": "root"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid node status 400, got %d", res.Code)
	}
}

func TestServerRejectsPeerRoleForNewNode(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"entityId": "entity-ada",
		"role": "peer",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected peer role status 400, got %d", res.Code)
	}
}

func TestServerRejectsBrowserPlacementForNewNode(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"entityId": "entity-ada",
		"role": "link",
		"placement": "browser",
		"platform": "chrome",
		"capabilities": ["browser.context"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected browser placement status 400, got %d", res.Code)
	}
}

func writeTestRegistry(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	dir := filepath.Join(root, "registry", "services")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir registry: %v", err)
	}

	writeManifest(t, dir, "telegram-headless.xallet.json", `{
  "id": "telegram-headless",
  "name": "Telegram Headless",
  "version": "0.1.0",
  "summary": "Local Telegram adapter for tests.",
  "category": "messaging",
  "capabilities": ["compose", "account-session"],
  "runners": {
    "local": {
      "driver": "compose",
      "composeFile": "docker-compose.yml",
      "services": ["telegram-bot"]
    }
  }
}`)
	writeManifest(t, dir, "whatsapp-headless.xallet.json", `{
  "id": "whatsapp-headless",
  "name": "WhatsApp Headless",
  "version": "0.1.0",
  "summary": "Local WhatsApp adapter for tests.",
  "category": "messaging",
  "capabilities": ["compose", "account-session"],
  "runners": {
    "local": {
      "driver": "compose",
      "composeFile": "docker-compose.yml",
      "services": ["whatsapp-bot"]
    }
  }
}`)
	writeManifest(t, dir, "render-webhook.xallet.json", `{
  "id": "render-webhook",
  "name": "Render Webhook",
  "version": "0.1.0",
  "summary": "Dynamic provider target for tests.",
  "category": "bot",
  "capabilities": ["serverless"],
  "runners": {
    "render": {
      "driver": "deploy-command",
      "action": "deploy",
      "cwd": "workloads/render-webhook",
      "binary": "render",
      "args": ["deploy"],
      "command": "render deploy"
    }
  }
}`)

	return root
}

func writeManifest(t *testing.T, dir string, name string, payload string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(payload), 0o644); err != nil {
		t.Fatalf("write manifest %s: %v", name, err)
	}
}

func containsHost(hosts []HostKind, target HostKind) bool {
	for _, host := range hosts {
		if host == target {
			return true
		}
	}
	return false
}
