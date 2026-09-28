package runtime

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	defaultDisplayViewerTTL = 5 * time.Minute
	maxDisplayViewerTTL     = time.Hour
)

type displayViewerCredential struct {
	Hash      [32]byte
	ExpiresAt time.Time
}

func newDisplayViewerCredential(ttlSeconds int, now time.Time) (string, displayViewerCredential, error) {
	ttl := defaultDisplayViewerTTL
	if ttlSeconds > 0 {
		ttl = time.Duration(ttlSeconds) * time.Second
	}
	if ttl <= 0 || ttl > maxDisplayViewerTTL {
		return "", displayViewerCredential{}, fmt.Errorf("viewer ttl must be between 1 second and %s", maxDisplayViewerTTL)
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", displayViewerCredential{}, fmt.Errorf("generate viewer credential: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	return token, displayViewerCredential{Hash: sha256.Sum256([]byte(token)), ExpiresAt: now.Add(ttl)}, nil
}

func viewerTokenFromRequest(r *http.Request) string {
	if token := strings.TrimSpace(r.Header.Get("X-Xallet-Viewer-Token")); token != "" {
		return token
	}
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authorization), "bearer ") {
		return strings.TrimSpace(authorization[len("bearer "):])
	}
	return ""
}

func (s *Server) authorizeDisplayViewer(id, token string, now time.Time) error {
	if strings.TrimSpace(token) == "" {
		return fmt.Errorf("display viewer credential is required")
	}
	hash := sha256.Sum256([]byte(token))
	s.viewerMu.Lock()
	defer s.viewerMu.Unlock()
	credential, ok := s.displayViewerCredentials[id]
	if !ok || !bytesEqual(credential.Hash[:], hash[:]) {
		return fmt.Errorf("display viewer credential is invalid")
	}
	if !now.Before(credential.ExpiresAt) {
		delete(s.displayViewerCredentials, id)
		delete(s.displayViewers, id)
		return fmt.Errorf("display viewer session %s has expired", id)
	}
	return nil
}

func bytesEqual(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var diff byte
	for i := range left {
		diff |= left[i] ^ right[i]
	}
	return diff == 0
}

func (s *Server) refreshDisplayViewer(id, token string, now time.Time) error {
	s.viewerMu.Lock()
	defer s.viewerMu.Unlock()
	hash := sha256.Sum256([]byte(token))
	credential := s.displayViewerCredentials[id]
	if strings.TrimSpace(token) == "" || !bytesEqual(credential.Hash[:], hash[:]) {
		return fmt.Errorf("display viewer credential is invalid")
	}
	if !now.Before(credential.ExpiresAt) {
		delete(s.displayViewerCredentials, id)
		delete(s.displayViewers, id)
		return fmt.Errorf("display viewer session %s has expired", id)
	}
	credential.ExpiresAt = now.Add(defaultDisplayViewerTTL)
	s.displayViewerCredentials[id] = credential
	session := s.displayViewers[id]
	session.ExpiresAt = credential.ExpiresAt
	s.displayViewers[id] = session
	return nil
}
