package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPermissionCommandsUsePublicOperations(t *testing.T) {
	for _, action := range []string{"approve", "reject", "enable", "disable", "revoke"} {
		t.Run(action, func(t *testing.T) {
			calls := 0
			id := "approval:one"
			if action == "enable" || action == "disable" || action == "revoke" {
				id = "grant:one"
			}
			client := testAPIClient(t, func(r *http.Request) *http.Response {
				calls++
				if r.Method != http.MethodPost || r.URL.Path != "/v1/permissions/"+id+"/actions" {
					t.Fatal("wrong permission endpoint")
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body["action"] != action {
					t.Fatal("wrong action")
				}
				return testResponse(r, http.StatusAccepted, `{"data":{"id":"op:one","status":"accepted"}}`)
			})
			var out strings.Builder
			if err := commandPermissions(context.Background(), client, []string{action, id}, &out); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || !strings.Contains(out.String(), "op:one") {
				t.Fatal("operation not returned or action repeated")
			}
		})
	}
}

func TestPermissionInspectionAndValidation(t *testing.T) {
	for _, args := range [][]string{{"list"}, {"show", "grant:one"}} {
		client := testAPIClient(t, func(r *http.Request) *http.Response {
			want := "/v1/permissions"
			if args[0] == "show" {
				want += "/grant:one"
			}
			if r.Method != http.MethodGet || r.URL.Path != want {
				t.Fatal("inspection must be read-only")
			}
			return testResponse(r, http.StatusOK, `{"data":[]}`)
		})
		if err := commandPermissions(context.Background(), client, args, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"approve"}, {"approve", ""}, {"approve", ".."}, {"list", "extra"}, {"revoke", "grant:one", "extra"}, {"delete", "grant:one"}} {
		if err := commandPermissions(context.Background(), nil, args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestPermissionCommandPreservesDenial(t *testing.T) {
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		return testResponse(r, http.StatusForbidden, `{"error":{"code":"forbidden","message":"ownership required"}}`)
	})
	var out strings.Builder
	if err := commandPermissions(context.Background(), client, []string{"approve", "approval:one"}, &out); err == nil || out.Len() != 0 {
		t.Fatal("denial was hidden or success output emitted")
	}
}
