package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWaitOperationCompletesAndReportsAttention(t *testing.T) {
	for _, final := range []string{"completed", "blocked", "requires_approval", "failed", "cancelled"} {
		t.Run(final, func(t *testing.T) {
			calls := 0
			client := testAPIClient(t, func(r *http.Request) *http.Response {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/operations/op-one" {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				statuses := []string{"accepted", "running", final}
				if calls >= len(statuses) {
					t.Fatal("polled past terminal/attention state")
				}
				status := statuses[calls]
				calls++
				return testResponse(r, http.StatusOK, `{"data":{"id":"op-one","status":"`+status+`","subject":"pocket-one"}}`)
			})
			var out strings.Builder
			err := waitOperation(context.Background(), client, "op-one", &out, time.Millisecond)
			if (err == nil) != (final == "completed") {
				t.Fatalf("status %s: %v", final, err)
			}
			if calls != 3 || !strings.Contains(out.String(), final) || !strings.Contains(out.String(), "pocket-one") || strings.Contains(out.String(), "accepted") {
				t.Fatalf("calls=%d output=%s", calls, out.String())
			}
		})
	}
}

func TestWaitOperationCancellationDoesNotCancelRemoteWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		if r.Method != http.MethodGet {
			t.Fatal("wait mutated remote Operation")
		}
		cancel()
		return testResponse(r, http.StatusOK, `{"data":{"status":"running"}}`)
	})
	if err := waitOperation(ctx, client, "op-one", io.Discard, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestOperationWaitRejectsInvalidOptions(t *testing.T) {
	for _, args := range [][]string{{"wait"}, {"wait", "id", "--timeout", "0s"}, {"wait", "id", "--timeout", "bad"}, {"unknown", "id"}} {
		if err := commandOperations(context.Background(), nil, args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
