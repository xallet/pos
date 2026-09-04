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
// macOS uses the login Keychain and Windows uses CurrentUser DPAPI. Linux
// keeps the explicit file-development provider because there is no universal
// non-interactive per-user secret service; this selection remains visible in
// the durable identity metadata.
func PlatformNodeKeyStore(statePath string) NodeKeyStore {
	switch runtime.GOOS {
	case "darwin":
		return macOSKeychainNodeKeyStore{}
	case "windows":
		return newWindowsDPAPINodeKeyStore(statePath, nil)
	default:
		return newFileNodeKeyStore(statePath)
	}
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

type nodeKeyCommandRunner interface {
	RunInput(input []byte, command string, args ...string) ([]byte, error)
}

type execNodeKeyCommandRunner struct{}

func (execNodeKeyCommandRunner) RunInput(input []byte, command string, args ...string) ([]byte, error) {
	process := exec.Command(command, args...)
	process.Stdin = strings.NewReader(string(input))
	return process.CombinedOutput()
}

// windowsDPAPINodeKeyStore protects peer keys with Windows DPAPI's CurrentUser
// scope. The encrypted blob is durable beside Xallet state, but only the same
// Windows user profile can decrypt it. Private key bytes travel through stdin
// and process memory only; they never appear in PowerShell arguments.
type windowsDPAPINodeKeyStore struct {
	directory string
	runner    nodeKeyCommandRunner
	fallback  *fileNodeKeyStore
}

func newWindowsDPAPINodeKeyStore(statePath string, runner nodeKeyCommandRunner) *windowsDPAPINodeKeyStore {
	if runner == nil {
		runner = execNodeKeyCommandRunner{}
	}
	return &windowsDPAPINodeKeyStore{
		directory: filepath.Join(filepath.Dir(statePath), "keys", "node"),
		runner:    runner, fallback: newFileNodeKeyStore(statePath),
	}
}

func (s *windowsDPAPINodeKeyStore) Provider() string { return "windows-dpapi-current-user" }

func (s *windowsDPAPINodeKeyStore) keyPath(reference string) (string, error) {
	if err := validateNodeKeyReference(reference); err != nil {
		return "", err
	}
	return filepath.Join(s.directory, reference+".dpapi"), nil
}

const windowsDPAPILoadScript = `$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.Security; $cipher=[IO.File]::ReadAllBytes($args[0]); $plain=[Security.Cryptography.ProtectedData]::Unprotect($cipher,$null,[Security.Cryptography.DataProtectionScope]::CurrentUser); [Console]::Out.Write([Convert]::ToBase64String($plain))`

const windowsDPAPISaveScript = `$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.Security; $encoded=[Console]::In.ReadToEnd().Trim(); $plain=[Convert]::FromBase64String($encoded); $cipher=[Security.Cryptography.ProtectedData]::Protect($plain,$null,[Security.Cryptography.DataProtectionScope]::CurrentUser); [IO.File]::WriteAllBytes($args[0],$cipher)`

func (s *windowsDPAPINodeKeyStore) Load(reference string) (ed25519.PrivateKey, error) {
	path, err := s.keyPath(reference)
	if err != nil {
		return nil, err
	}
	output, err := s.runner.RunInput(nil, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsDPAPILoadScript, path)
	if err != nil {
		if s.fallback != nil {
			legacy, legacyErr := s.fallback.Load(reference)
			if legacyErr == nil {
				if saveErr := s.Save(reference, legacy); saveErr != nil {
					return nil, fmt.Errorf("migrate development node key to Windows DPAPI: %w", saveErr)
				}
				if legacyPath, pathErr := s.fallback.keyPath(reference); pathErr == nil {
					_ = os.Remove(legacyPath)
				}
				return legacy, nil
			}
		}
		return nil, fmt.Errorf("load node key with Windows DPAPI: %w: %s", err, strings.TrimSpace(string(output)))
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(output)))
	if err != nil || len(decoded) != ed25519.PrivateKeySize {
		return nil, errors.New("Windows DPAPI node key material is invalid")
	}
	return ed25519.PrivateKey(decoded), nil
}

func (s *windowsDPAPINodeKeyStore) Save(reference string, key ed25519.PrivateKey) error {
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
	input := []byte(base64.StdEncoding.EncodeToString(key))
	output, err := s.runner.RunInput(input, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsDPAPISaveScript, path)
	clearSecurityBytes(input)
	if err != nil {
		return fmt.Errorf("store node key with Windows DPAPI: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func validateNodeKeyReference(reference string) error {
	if reference == "" || strings.ContainsAny(reference, `/\\`) || reference == "." || reference == ".." {
		return errors.New("node key reference is invalid")
	}
	return nil
}
