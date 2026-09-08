package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPermissionHTTPApprovalRemainsActionBound(t *testing.T) {
	for _, decision := range []string{"approve", "reject"} {
		t.Run(decision, func(t *testing.T) {
			store, control := newRoutingTestStore(t)
			if _, err := control.PutEntity(EntityInput{ID: "entity-http", DisplayName: "Test"}); err != nil {
				t.Fatal(err)
			}
			identity, err := store.LocalIdentity()
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range []NodeRecordInput{
				{NodeID: identity.NodeID, EntityID: "entity-http", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted},
				{NodeID: "remote-test", EntityID: "entity-http", NodeKind: NodeKindGuest, PeerRole: PeerRoleSync, Placement: NodePlacementRemote, TrustLevel: NodeTrustPaired},
			} {
				if _, err := store.UpsertNode(node); err != nil {
					t.Fatal(err)
				}
			}
			load := Manifest{ID: "66666666-6666-4666-8666-666666666666", ServiceID: "test.service"}
			placement := LoadPlacement{LoadID: load.ID, ServiceID: load.ServiceID, PocketID: "test-pocket", EntityID: "entity-http", TargetNodeID: "remote-test", EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: time.Now(), UpdatedAt: time.Now()}
			grant, err := control.UpsertLoadGrant(LoadGrantInput{Name: "Run test", ServiceID: load.ServiceID, PocketID: placement.PocketID, TargetNodeID: placement.TargetNodeID, Actions: []string{"start", "stop"}, Approval: ApprovalEveryTime})
			if err != nil {
				t.Fatal(err)
			}
			approval, allowed, err := control.AuthorizeLoadAction(load, placement, "start", grant.ID, "")
			if err != nil || allowed || approval.Status != LoadApprovalPending {
				t.Fatalf("pending approval: %v", err)
			}
			s := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
			s.requireAdmin, s.adminToken = true, "test-only"
			handler := s.Routes()
			path := "/v1/permissions/approval:" + approval.ID
			request := httptest.NewRequest(http.MethodPost, path+"/actions", strings.NewReader(`{"action":"`+decision+`"}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer test-only")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, request)
			if w.Code != http.StatusAccepted {
				t.Fatalf("decision: %d %s", w.Code, w.Body.String())
			}
			var response struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			waitForPermissionOperation(t, control, response.Data.ID, OperationCompleted)
			persisted, err := control.GetLoadApproval(approval.ID)
			wantStatus := LoadApprovalRejected
			if decision == "approve" {
				wantStatus = LoadApprovalApproved
			}
			if err != nil || persisted.Status != wantStatus {
				t.Fatalf("decision was not persisted: %v", err)
			}
			_, allowed, err = control.AuthorizeLoadAction(load, placement, "start", "", approval.ID)
			if decision == "approve" && (err != nil || !allowed) {
				t.Fatalf("approved original action rejected: %v", err)
			}
			if decision == "reject" && allowed {
				t.Fatal("rejected action admitted")
			}
			if _, allowed, _ := control.AuthorizeLoadAction(load, placement, "stop", "", approval.ID); allowed {
				t.Fatal("decision authorized a different action")
			}
		})
	}
}

func TestPermissionHTTPActionsProduceObservableOperations(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-http-permission", DisplayName: "Test"}); err != nil {
		t.Fatal(err)
	}
	grant, err := control.UpsertPocketGrant(PocketGrantInput{Name: "Run test", ServiceID: "test.service", Actions: []string{"start"}, Approval: ApprovalEveryTime})
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	s.requireAdmin, s.adminToken = true, "test-only"
	handler := s.Routes()
	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	path := "/v1/permissions/pocket-grant:" + grant.ID
	if w := call(http.MethodPost, path+"/actions", `{"action":"disable"}`, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized action status %d", w.Code)
	}
	current, err := control.GetLoadGrant(grant.ID)
	if err != nil || !current.Enabled {
		t.Fatal("unauthorized request changed permission")
	}
	for _, tc := range []struct{ action, status string }{{"disable", "disabled"}, {"enable", "active"}, {"revoke", "revoked"}} {
		w := call(http.MethodPost, path+"/actions", `{"action":"`+tc.action+`"}`, "test-only")
		if w.Code != http.StatusAccepted {
			t.Fatalf("%s: status %d: %s", tc.action, w.Code, w.Body.String())
		}
		var response struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.ID == "" {
			t.Fatal("missing Operation")
		}
		waitForPermissionOperation(t, control, response.Data.ID, OperationCompleted)
		w = call(http.MethodGet, "/v1/operations/"+response.Data.ID, "", "test-only")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"completed"`) {
			t.Fatal("Operation not observable over HTTP")
		}
		w = call(http.MethodGet, path, "", "test-only")
		var permission struct {
			Data struct {
				Status string `json:"status"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &permission); err != nil || w.Code != http.StatusOK || permission.Data.Status != tc.status {
			t.Fatalf("permission projection: %d %s", w.Code, w.Body.String())
		}
	}
	w := call(http.MethodPost, path+"/actions", `{"action":"enable"}`, "test-only")
	if w.Code != http.StatusAccepted {
		t.Fatalf("re-enable should report its durable outcome: %d", w.Code)
	}
	var failed struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &failed); err != nil {
		t.Fatal(err)
	}
	waitForPermissionOperation(t, control, failed.Data.ID, OperationFailed)
	current, err = control.GetLoadGrant(grant.ID)
	if err != nil || current.Enabled || current.RevokedAt == nil {
		t.Fatal("HTTP action resurrected a revoked permission")
	}
}
