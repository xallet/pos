package runtime

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// NodeKeyStore owns private node-signing material. Runtime state stores only
// its provider name and opaque reference; the private key is loaded into
// memory only for signing. Platform providers (Keychain/CNG/Secret Service)
// can implement the same narrow contract without changing routing code.
type NodeKeyStore interface {
	Provider() string
	Load(reference string) (ed25519.PrivateKey, error)
	Save(reference string, key ed25519.PrivateKey) error
}

type memoryNodeKeyStore struct {
	mu   sync.Mutex
	keys map[string]ed25519.PrivateKey
}

func newMemoryNodeKeyStore() *memoryNodeKeyStore {
	return &memoryNodeKeyStore{keys: map[string]ed25519.PrivateKey{}}
}

func (s *memoryNodeKeyStore) Provider() string { return "memory" }

func (s *memoryNodeKeyStore) Load(reference string) (ed25519.PrivateKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, found := s.keys[reference]
	if !found {
		return nil, os.ErrNotExist
	}
	return append(ed25519.PrivateKey(nil), key...), nil
}

func (s *memoryNodeKeyStore) Save(reference string, key ed25519.PrivateKey) error {
	if reference == "" || len(key) != ed25519.PrivateKeySize {
		return errors.New("node key reference and ed25519 private key are required")
	}
	s.mu.Lock()
	s.keys[reference] = append(ed25519.PrivateKey(nil), key...)
	s.mu.Unlock()
	return nil
}

// fileNodeKeyStore is the explicit development provider. Its key material is
// separated from state.json/control.db and written under mode 0600. Production
// entrypoints may replace it with a platform provider before the Store loads.
type fileNodeKeyStore struct{ directory string }

func newFileNodeKeyStore(statePath string) *fileNodeKeyStore {
	return &fileNodeKeyStore{directory: filepath.Join(filepath.Dir(statePath), "keys", "node")}
}

func (s *fileNodeKeyStore) Provider() string { return "file-development" }

func (s *fileNodeKeyStore) keyPath(reference string) (string, error) {
	if err := validateNodeKeyReference(reference); err != nil {
		return "", err
	}
	return filepath.Join(s.directory, reference+".ed25519"), nil
}

func (s *fileNodeKeyStore) Load(reference string) (ed25519.PrivateKey, error) {
	path, err := s.keyPath(reference)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(body)))
	if err != nil || len(decoded) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("node key material is invalid")
	}
	return ed25519.PrivateKey(decoded), nil
}

func (s *fileNodeKeyStore) Save(reference string, key ed25519.PrivateKey) error {
	path, err := s.keyPath(reference)
	if err != nil {
		return err
	}
	if len(key) != ed25519.PrivateKeySize {
		return errors.New("node private key is invalid")
	}
	if err := os.MkdirAll(s.directory, 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(base64.RawStdEncoding.EncodeToString(key)), 0o600)
}

// PlatformNodeKeyStore returns the provider used by the xalletd entrypoint.
// macOS uses the login Keychain. Other platforms keep the explicit
// file-development provider until their native CNG/DPAPI or Secret Service
// providers are added; this selection is visible in the durable reference.
func PlatformNodeKeyStore(statePath string) NodeKeyStore {
	if runtime.GOOS == "darwin" {
		return macOSKeychainNodeKeyStore{}
	}
	return newFileNodeKeyStore(statePath)
}

// DevelopmentNodeKeyStore returns the explicit filesystem provider for local
// development and isolated acceptance runs. Production entrypoints should
// continue using PlatformNodeKeyStore so private node keys use the platform
// credential store where one is available.
func DevelopmentNodeKeyStore(statePath string) NodeKeyStore {
	return newFileNodeKeyStore(statePath)
}

type macOSKeychainNodeKeyStore struct{}

const macOSNodeKeychainService = "com.xallet.node-key.v1"

func (macOSKeychainNodeKeyStore) Provider() string { return "macos-keychain" }

func (macOSKeychainNodeKeyStore) Load(reference string) (ed25519.PrivateKey, error) {
	if err := validateNodeKeyReference(reference); err != nil {
		return nil, err
	}
	output, err := exec.Command("security", "find-generic-password", "-s", macOSNodeKeychainService, "-a", reference, "-w").Output()
	if err != nil {
		return nil, err
	}
	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(output)))
	if err != nil || len(decoded) != ed25519.PrivateKeySize {
		return nil, errors.New("Keychain node key material is invalid")
	}
	return ed25519.PrivateKey(decoded), nil
}

func (macOSKeychainNodeKeyStore) Save(reference string, key ed25519.PrivateKey) error {
	if err := validateNodeKeyReference(reference); err != nil {
		return err
	}
	if len(key) != ed25519.PrivateKeySize {
		return errors.New("node private key is invalid")
	}
	command := macOSKeychainSaveCommand(reference, key)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("store node key in macOS Keychain: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// The macOS security tool explicitly documents `-w <password>` as insecure
// because the password becomes visible in process arguments. Leaving `-w` as
// the final argument prompts for the value and its confirmation; feed both
// prompts through stdin so a generated node key never appears in a process
// listing or leaves xalletd waiting for interactive input.
func macOSKeychainSaveCommand(reference string, key ed25519.PrivateKey) *exec.Cmd {
	command := exec.Command("security", "add-generic-password", "-U", "-s", macOSNodeKeychainService, "-a", reference, "-w")
	encoded := base64.RawStdEncoding.EncodeToString(key)
	command.Stdin = strings.NewReader(encoded + "\n" + encoded + "\n")
	return command
}

func validateNodeKeyReference(reference string) error {
	if reference == "" || strings.ContainsAny(reference, `/\\`) || reference == "." || reference == ".." {
		return errors.New("node key reference is invalid")
	}
	return nil
}
