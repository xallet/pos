package runtime

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersistentNodeIdentityKeepsPrivateKeyOutOfRuntimeState(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := store.localIdentityForSigning()
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("node-key-store")
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(ed25519.PrivateKey(privateKey), payload)
	_ = store.ControlPlane().Close()
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), identity.PrivateKey) || strings.Contains(string(raw), "\"privateKey\"") {
		t.Fatalf("runtime snapshot persisted node private key: %s", raw)
	}
	if !strings.Contains(string(raw), "file-development") || !strings.Contains(string(raw), identity.KeyReference) {
		t.Fatalf("runtime snapshot is missing the non-secret key provider reference: %s", raw)
	}
	reopened, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.ControlPlane().Close()
	loaded, err := reopened.localIdentityForSigning()
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(loaded.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.NodeID != identity.NodeID || !ed25519.Verify(ed25519.PublicKey(publicKey), payload, signature) {
		t.Fatalf("reopened key identity does not match: %#v", loaded)
	}
}

func TestPersistentNodeIdentityMigratesLegacyStateKeyIntoKeyStore(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	legacyState := map[string]any{
		"version": 9,
		"localIdentity": map[string]any{
			"nodeId":     "local_legacy",
			"publicKey":  base64.RawStdEncoding.EncodeToString(publicKey),
			"privateKey": base64.RawStdEncoding.EncodeToString(privateKey),
			"createdAt":  time.Now().UTC().Format(time.RFC3339Nano),
		},
		"nodes":            []any{},
		"controlEvents":    []any{},
		"runtimeManifests": []any{},
		"pairingTokens":    []any{},
	}
	body, err := json.Marshal(legacyState)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, body, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	identity, err := store.localIdentityForSigning()
	if err != nil {
		t.Fatal(err)
	}
	if identity.NodeID != "local_legacy" || identity.KeyProvider != "file-development" || identity.KeyReference == "" {
		t.Fatalf("legacy identity was not migrated: %#v", identity)
	}
	if identity.PrivateKey != base64.RawStdEncoding.EncodeToString(privateKey) {
		t.Fatal("legacy private key changed during migration")
	}

	persisted, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), "\"privateKey\"") || strings.Contains(string(persisted), identity.PrivateKey) {
		t.Fatalf("migrated runtime snapshot retained private key: %s", persisted)
	}
	if !strings.Contains(string(persisted), identity.KeyReference) {
		t.Fatalf("migrated runtime snapshot is missing key reference: %s", persisted)
	}
	if _, err := newFileNodeKeyStore(statePath).Load(identity.KeyReference); err != nil {
		t.Fatalf("migrated signing key was not stored separately: %v", err)
	}
}

func TestPersistentStoreObservesWhenProtectedNodeKeyIsUnavailable(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	persisted := map[string]any{
		"version": 10,
		"localIdentity": map[string]any{
			"nodeId":       "local_observer",
			"publicKey":    base64.RawStdEncoding.EncodeToString(publicKey),
			"keyProvider":  "file-development",
			"keyReference": "node-local_observer",
			"createdAt":    time.Now().UTC().Format(time.RFC3339Nano),
		},
		"nodes":            []any{},
		"controlEvents":    []any{},
		"runtimeManifests": []any{},
	}
	body, err := json.Marshal(persisted)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, body, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatalf("public Computer observation should survive an unavailable signing key: %v", err)
	}
	defer store.ControlPlane().Close()
	identity, err := store.LocalIdentity()
	if err != nil || identity.NodeID != "local_observer" {
		t.Fatalf("public local identity is unavailable: identity=%+v err=%v", identity, err)
	}
	if _, err := store.localIdentityForSigning(); err == nil {
		t.Fatal("peer signing must fail closed when the protected key is unavailable")
	}
}

func TestFileNodeKeyStoreRejectsUnsafeReference(t *testing.T) {
	store := newFileNodeKeyStore(filepath.Join(t.TempDir(), "state.json"))
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save("../escape", privateKey); err == nil {
		t.Fatal("path traversal key reference must be rejected")
	}
}

func TestMacOSKeychainSaveDoesNotPutPrivateKeyInProcessArguments(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.RawStdEncoding.EncodeToString(privateKey)
	command := macOSKeychainSaveCommand("node-test", privateKey)
	for _, argument := range command.Args {
		if argument == encoded {
			t.Fatalf("private key must not be passed as a security process argument: %#v", command.Args)
		}
	}
	if command.Args[len(command.Args)-1] != "-w" {
		t.Fatalf("security password prompt must be final argument: %#v", command.Args)
	}
	stdin, err := io.ReadAll(command.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	want := encoded + "\n" + encoded + "\n"
	if string(stdin) != want {
		t.Fatalf("security password prompts must receive the same private key twice: got %q want %q", stdin, want)
	}
}
