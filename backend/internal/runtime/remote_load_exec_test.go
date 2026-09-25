package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type remoteExecTestEngine struct {
	*fakeContainerEngine
	output string
}

func (e *remoteExecTestEngine) Exec(_ context.Context, _ EngineInstance, command []string) (string, error) {
	e.record("exec " + strings.Join(command, " "))
	return e.output, nil
}

func (e *remoteExecTestEngine) Stats(context.Context, EngineInstance) (map[string]string, error) {
	return map[string]string{}, nil
}

func (e *remoteExecTestEngine) Events(context.Context, string, string) (string, error) {
	return "", nil
}

func (e *remoteExecTestEngine) PruneImages(context.Context) (string, error)  { return "", nil }
func (e *remoteExecTestEngine) PruneVolumes(context.Context) (string, error) { return "", nil }

func TestValidateRemoteExecCommandIsBoundedAndVectorOnly(t *testing.T) {
	if err := validateRemoteExecCommand([]string{"python", "-c", "print('ok')"}); err != nil {
		t.Fatalf("valid argument vector rejected: %v", err)
	}
	for _, command := range [][]string{
		nil,
		{""},
		{"sh", "-c", "echo ok\x00"},
	} {
		if err := validateRemoteExecCommand(command); err == nil {
			t.Fatalf("expected invalid command %q to be rejected", command)
		}
	}
}

func TestRemoteLoadExecRequiresSignatureApprovalAndSingleUseNonce(t *testing.T) {
	store, control := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	sourcePublic, sourcePrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-exec", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted},
		{NodeID: "coordinator", EntityID: "entity-exec", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: base64.RawStdEncoding.EncodeToString(sourcePublic), TrustLevel: NodeTrustTrusted},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := control.PutEntity(EntityInput{ID: "entity-exec", DisplayName: "Exec", CoordinatorNodeID: "coordinator"}); err != nil {
		t.Fatal(err)
	}
	load := Manifest{
		ID: "abababab-abab-4aba-8aba-abababababab", ServiceID: "remote-exec",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/exec:1", Engine: EnginePlacement{Pin: EngineDocker}}}},
	}
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SavePocket(PocketSpec{Name: load.ID, Items: map[string]PocketItem{"main": {Image: load.Hosts[HostDesktop].Driver.Image}}}, PocketPlan{PocketID: load.ID, Name: load.ID, Items: []PlannedItem{{ItemID: "main", PocketID: load.ID, Replicas: 1, EngineID: EngineDocker}}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := store.SetPocketRuntime(load.ID, PocketRunning, []Load{{LoadID: "inner-load", ID: "inner-id", PocketID: load.ID, ServiceID: "main", Replica: 1, EngineID: EngineDocker, EngineNativeID: "native", Status: LoadRunning, CreatedAt: now, UpdatedAt: now}}, ""); err != nil {
		t.Fatal(err)
	}
	placement := LoadPlacement{LoadID: load.ID, ServiceID: load.ServiceID, EntityID: "entity-exec", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}
	if err := control.applyLoadPlacement(placement); err != nil {
		t.Fatal(err)
	}
	approval := LoadApproval{ID: "approval-exec", EntityID: "entity-exec", GrantID: "grant-exec", LoadID: load.ID, ServiceID: load.ServiceID, TargetNodeID: identity.NodeID, PlacementRevision: 1, Action: "exec", Status: LoadApprovalApproved, RequestedByNodeID: "coordinator", ApprovedByNodeID: "coordinator", CreatedAt: now, UpdatedAt: now}
	if err := control.applyLoadApproval(approval); err != nil {
		t.Fatal(err)
	}
	engine := &remoteExecTestEngine{fakeContainerEngine: &fakeContainerEngine{id: EngineDocker, mu: &sync.Mutex{}, ops: &[]string{}}, output: "command output"}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetOCIRuntime(nil, NewContainerEngineRegistry(engine))
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog([]Manifest{load}), store, supervisor)
	persistedPlacement, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		t.Fatal(err)
	}
	input := RemoteLoadExecInput{SourceNodeID: "coordinator", LoadID: load.ID, PocketID: persistedPlacement.PocketID, PlacementRevision: 1, ApprovalID: approval.ID, Command: []string{"python", "--version"}, Nonce: "exec-once", Approval: &approval}
	input.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(sourcePrivate, []byte(remoteLoadExecSigningPayload(input))))
	body, _ := json.Marshal(input)
	request := httptest.NewRequest(http.MethodPost, "/api/loads/exec", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected remote exec success, got %d: %s", response.Code, response.Body.String())
	}
	var result RemoteLoadExecResult
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil || result.Output != "command output" {
		t.Fatalf("unexpected exec result: %+v err=%v", result, err)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/loads/exec", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("expected nonce replay rejection, got %d: %s", response.Code, response.Body.String())
	}
}
