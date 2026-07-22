package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestNearbyService(t *testing.T) *NearbyService {
	t.Helper()
	service := NewNearbyService("desktop-node", t.TempDir())
	now := service.now()
	service.session = &NearbySession{
		ID: "test-session", AdvertiserNodeID: "desktop-node", State: NearbySessionOpen,
		BootstrapSecret: "test-secret", CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		Limits: NearbyLimits{MaxFileBytes: 1 << 20, MaxSessionBytes: 4 << 20, MaxTransfers: 2, MaxApprovedPeers: 1},
	}
	service.peers = map[string]*NearbyPeer{}
	service.files = map[string]*NearbyFile{}
	service.port = 4321
	service.allowedHosts = map[string]bool{"127.0.0.1:4321": true}
	return service
}

func nearbyRequest(service *NearbyService, method, path string, body *bytes.Reader, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "http://127.0.0.1:4321"+path, body)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response := httptest.NewRecorder()
	service.Handler().ServeHTTP(response, request)
	return response
}

func joinNearbyPeer(t *testing.T, service *NearbyService) (NearbyPeer, string) {
	t.Helper()
	body := bytes.NewBufferString(`{"secret":"test-secret","displayName":"Test phone","platform":"mobile-web"}`)
	response := nearbyRequest(service, http.MethodPost, "/nearby/test-session/join", bytes.NewReader(body.Bytes()), map[string]string{"Content-Type": "application/json"})
	if response.Code != http.StatusCreated {
		t.Fatalf("join status %d: %s", response.Code, response.Body.String())
	}
	var joined struct {
		Peer  NearbyPeer `json:"peer"`
		Token string     `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&joined); err != nil {
		t.Fatal(err)
	}
	return joined.Peer, joined.Token
}

func TestNearbyQuickShareApprovalUploadAndDownload(t *testing.T) {
	service := newTestNearbyService(t)
	peer, token := joinNearbyPeer(t, service)
	auth := map[string]string{"Authorization": "Bearer " + token}
	response := nearbyRequest(service, http.MethodGet, "/nearby/test-session/files", bytes.NewReader(nil), auth)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected pending peer to be forbidden, got %d", response.Code)
	}
	if _, err := service.ApprovePeer(peer.ID, true); err != nil {
		t.Fatal(err)
	}

	payload := []byte("hello from a nearby phone")
	headers := map[string]string{"Authorization": "Bearer " + token, "X-Xallet-File-Name": "../../greeting.txt", "X-Xallet-File-Size": fmt.Sprint(len(payload))}
	response = nearbyRequest(service, http.MethodPost, "/nearby/test-session/files", bytes.NewReader(payload), headers)
	if response.Code != http.StatusCreated {
		t.Fatalf("upload status %d: %s", response.Code, response.Body.String())
	}
	var uploaded NearbyFile
	if err := json.NewDecoder(response.Body).Decode(&uploaded); err != nil {
		t.Fatal(err)
	}
	if uploaded.Name != "greeting.txt" {
		t.Fatalf("unsafe name was not sanitized: %q", uploaded.Name)
	}
	written, err := os.ReadFile(filepath.Join(service.inboxRoot, "Nearby Inbox", service.now().Format("2006-01-02"), "greeting.txt"))
	if err != nil || !bytes.Equal(written, payload) {
		t.Fatalf("uploaded file mismatch: %v", err)
	}

	offerPath := filepath.Join(t.TempDir(), "desktop.txt")
	if err := os.WriteFile(offerPath, []byte("from desktop"), 0o600); err != nil {
		t.Fatal(err)
	}
	offered, err := service.OfferFiles([]string{offerPath})
	if err != nil {
		t.Fatal(err)
	}
	headers = map[string]string{"Authorization": "Bearer " + token, "Range": "bytes=0-3"}
	response = nearbyRequest(service, http.MethodGet, "/nearby/test-session/files/"+offered[0].ID, bytes.NewReader(nil), headers)
	if response.Code != http.StatusPartialContent || response.Body.String() != "from" {
		t.Fatalf("range download got %d %q", response.Code, response.Body.String())
	}
}

func TestNearbyRejectsInvalidSecretHostChecksumAndQuota(t *testing.T) {
	service := newTestNearbyService(t)
	response := nearbyRequest(service, http.MethodPost, "/nearby/test-session/join", bytes.NewReader([]byte(`{"secret":"wrong"}`)), nil)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expected invalid secret rejection, got %d", response.Code)
	}
	request := httptest.NewRequest(http.MethodGet, "http://attacker.example:9999/nearby/test-session/", nil)
	recorder := httptest.NewRecorder()
	service.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected host rejection, got %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4321/nearby/test-session/", nil)
	request.Header.Set("Origin", "http://attacker.example")
	recorder = httptest.NewRecorder()
	service.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected origin rejection, got %d", recorder.Code)
	}
	peer, token := joinNearbyPeer(t, service)
	if _, err := service.ApprovePeer(peer.ID, true); err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Authorization": "Bearer " + token, "X-Xallet-File-Name": "bad.txt", "X-Xallet-File-Size": "3", "X-Xallet-File-SHA256": strings.Repeat("0", 64)}
	response = nearbyRequest(service, http.MethodPost, "/nearby/test-session/files", bytes.NewReader([]byte("bad")), headers)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "checksum") {
		t.Fatalf("expected checksum rejection, got %d %s", response.Code, response.Body.String())
	}
	headers["X-Xallet-File-Size"] = fmt.Sprint(service.session.Limits.MaxFileBytes + 1)
	response = nearbyRequest(service, http.MethodPost, "/nearby/test-session/files", bytes.NewReader(nil), headers)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected quota rejection, got %d", response.Code)
	}
}

func TestNearbyExpiryAndSingleApprovedPeer(t *testing.T) {
	service := newTestNearbyService(t)
	first, _ := joinNearbyPeer(t, service)
	second, _ := joinNearbyPeer(t, service)
	if _, err := service.ApprovePeer(first.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApprovePeer(second.ID, true); err == nil {
		t.Fatal("expected a second approved peer to be rejected")
	}
	service.mu.Lock()
	service.session.ConnectedUntil = service.now().Add(-time.Second)
	service.mu.Unlock()
	response := nearbyRequest(service, http.MethodGet, "/nearby/test-session/", bytes.NewReader(nil), nil)
	if response.Code != http.StatusGone {
		t.Fatalf("expected expired session status, got %d", response.Code)
	}
}
