package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestClientRejectsUnsafeBaseURLs(t *testing.T) {
	for _, address := range []string{"file:///tmp/xallet", "http://remote.example", "http://192.168.1.1:8090", "https://user:secret@example.test", "https://example.test?secret=value", "https://example.test#secret"} {
		_, err := newAPIClient(cliConfig{baseURL: address})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe URL accepted or disclosed: %v", err)
		}
	}
	for _, address := range []string{"http://127.0.0.1:8090", "http://localhost:8090", "http://[::1]:8090", "https://remote.example"} {
		if _, err := newAPIClient(cliConfig{baseURL: address}); err != nil {
			t.Fatalf("valid address rejected: %v", err)
		}
	}
}

func TestClientDoesNotRedirectCredentialedRequest(t *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetCalls.Add(1); w.WriteHeader(http.StatusNoContent) }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("missing source credential")
		}
		http.Redirect(w, r, target.URL+"/v1/status", http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	client, err := newAPIClient(cliConfig{baseURL: source.URL, token: "fixture-token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := commandStatus(context.Background(), client, io.Discard); err == nil {
		t.Fatal("redirect accepted")
	}
	if targetCalls.Load() != 0 {
		t.Fatal("credentialed request followed redirect")
	}
}

func TestClientRejectsOversizeResponse(t *testing.T) {
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		return testResponse(r, http.StatusOK, `{"data":"`+strings.Repeat("x", 4<<20)+`"}`)
	})
	if err := commandStatus(context.Background(), client, io.Discard); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized response: %v", err)
	}
}
