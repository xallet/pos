package runtimeinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const installationSchema = "xallet.backend.install.v1"

// BackendConfig describes an independently installed backend. Source roots
// are build/release inputs; the resulting layout is the only root referenced
// by the OS service definition.
type BackendConfig struct {
	Platform      string
	ArtifactDir   string
	RegistryDir   string
	PackagesDir   string
	MigratorDir   string
	InstallRoot   string
	DataRoot      string
	IPCRoot       string
	ServiceDir    string
	Port          int
	KeyProvider   string
	UserID        string
	Version       string
	ReplaceLegacy bool
}

// BackendLayout is the stable installation layout used by xalletd.
type BackendLayout struct {
	InstallRoot    string `json:"installRoot"`
	DaemonPath     string `json:"daemonPath"`
	RegistryRoot   string `json:"registryRoot"`
	PackagesRoot   string `json:"packagesRoot"`
	MigratorRoot   string `json:"migratorRoot"`
	DataRoot       string `json:"dataRoot"`
	IPCRoot        string `json:"ipcRoot"`
	ServiceDir     string `json:"serviceDir"`
	DefinitionPath string `json:"definitionPath"`
}

type installationManifest struct {
	Schema       string `json:"schema"`
	Version      string `json:"version"`
	Platform     string `json:"platform"`
	InstallRoot  string `json:"installRoot"`
	DaemonPath   string `json:"daemonPath"`
	RegistryRoot string `json:"registryRoot"`
	PackagesRoot string `json:"packagesRoot"`
	MigratorRoot string `json:"migratorRoot"`
	DataRoot     string `json:"dataRoot"`
	IPCRoot      string `json:"ipcRoot"`
	ServiceDir   string `json:"serviceDir"`
	Port         int    `json:"port"`
	KeyProvider  string `json:"keyProvider"`
	DaemonSHA256 string `json:"daemonSha256"`
	InstalledAt  string `json:"installedAt"`
}

// BackendInstallResult is returned by install and upgrade operations.
type BackendInstallResult struct {
	Layout         BackendLayout `json:"layout"`
	Version        string        `json:"version"`
	Installed      bool          `json:"installed"`
	Upgraded       bool          `json:"upgraded"`
	Service        string        `json:"service"`
	StatePreserved bool          `json:"statePreserved"`
}

// DefaultBackendConfig returns the per-user backend locations for the host
// operating system. It does not create directories or inspect the machine.
func DefaultBackendConfig(platform string) (BackendConfig, error) {
	platform = normalizePlatform(platform)
	if platform != "darwin" && platform != "linux" && platform != "windows" {
		return BackendConfig{}, errors.New("unsupported backend platform")
	}
	home, err := currentHome(platform)
	if err != nil {
		return BackendConfig{}, err
	}
	var root string
	switch platform {
	case "darwin":
		root = filepath.Join(home, "Library", "Application Support", "Xallet", "Backend")
	case "windows":
		base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		root = filepath.Join(base, "Xallet", "Backend")
	default:
		base := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		root = filepath.Join(base, "xallet", "backend")
	}
	dataRoot := filepath.Join(filepath.Dir(root), "State")
	ipcRoot := filepath.Join(filepath.Dir(root), "IPC")
	serviceDir := defaultServiceDirectory(platform, home, root)
	return BackendConfig{
		Platform:    platform,
		InstallRoot: root,
		DataRoot:    dataRoot,
		IPCRoot:     ipcRoot,
		ServiceDir:  serviceDir,
		Port:        8090,
		KeyProvider: "platform",
		Version:     "development",
	}, nil
}

func normalizePlatform(platform string) string {
	platform = strings.ToLower(strings.TrimSpace(platform))
	if platform == "macos" {
		return "darwin"
	}
	if platform == "win32" {
		return "windows"
	}
	return platform
}

func currentHome(platform string) (string, error) {
	key := "HOME"
	if platform == "windows" {
		key = "USERPROFILE"
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value, nil
		}
		key = "HOMEDRIVE"
		drive := strings.TrimSpace(os.Getenv(key))
		directory := strings.TrimSpace(os.Getenv("HOMEPATH"))
		if drive != "" && directory != "" {
			return drive + directory, nil
		}
	}
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value, nil
	}
	return "", fmt.Errorf("%s is not set; cannot resolve backend installation", key)
}

func defaultServiceDirectory(platform, home, installRoot string) string {
	switch platform {
	case "darwin":
		return filepath.Join(home, "Library", "LaunchAgents")
	case "linux":
		return filepath.Join(home, ".config", "systemd", "user")
	default:
		return filepath.Join(installRoot, "service")
	}
}

func (c BackendConfig) layout() (BackendLayout, error) {
	platform := normalizePlatform(c.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform == "windows" {
		if !windowsAbsolutePath(c.InstallRoot) || !windowsAbsolutePath(c.DataRoot) || !windowsAbsolutePath(c.IPCRoot) {
			return BackendLayout{}, errors.New("Windows backend roots must be absolute local paths")
		}
	} else {
		for _, value := range []string{c.InstallRoot, c.DataRoot, c.IPCRoot} {
			if !filepath.IsAbs(value) || !validText(value) {
				return BackendLayout{}, errors.New("backend roots must be absolute valid paths")
			}
		}
	}
	if strings.TrimSpace(c.InstallRoot) == "" || strings.TrimSpace(c.DataRoot) == "" || strings.TrimSpace(c.IPCRoot) == "" {
		return BackendLayout{}, errors.New("backend installation, data, and IPC roots are required")
	}
	if sameOrNested(c.InstallRoot, c.DataRoot) || sameOrNested(c.InstallRoot, c.IPCRoot) || sameOrNested(c.DataRoot, c.InstallRoot) || sameOrNested(c.IPCRoot, c.InstallRoot) {
		return BackendLayout{}, errors.New("backend installation, data, and IPC roots must be separate")
	}
	if c.Port == 0 {
		c.Port = 8090
	}
	if c.Port < 1024 || c.Port > 65535 {
		return BackendLayout{}, errors.New("backend service port must be between 1024 and 65535")
	}
	if c.KeyProvider == "" {
		c.KeyProvider = "platform"
	}
	if c.KeyProvider != "platform" && c.KeyProvider != "file" {
		return BackendLayout{}, errors.New("unsupported backend key provider")
	}
	if !filepath.IsAbs(c.ServiceDir) || !validText(c.ServiceDir) {
		return BackendLayout{}, errors.New("backend service directory must be absolute valid text")
	}
	executable := "xalletd"
	if platform == "windows" {
		executable += ".exe"
	}
	definition := "xalletd.service"
	if platform == "darwin" {
		definition = "com.xallet.plist"
	}
	if platform == "windows" {
		definition = "Xallet Runtime.xml"
	}
	return BackendLayout{
		InstallRoot:    filepath.Clean(c.InstallRoot),
		DaemonPath:     filepath.Join(c.InstallRoot, "bin", executable),
		RegistryRoot:   filepath.Join(c.InstallRoot, "infra", "registry"),
		PackagesRoot:   filepath.Join(c.InstallRoot, "dist", "packages"),
		MigratorRoot:   filepath.Join(c.InstallRoot, "components", "workers", "database-migrator"),
		DataRoot:       filepath.Clean(c.DataRoot),
		IPCRoot:        filepath.Clean(c.IPCRoot),
		ServiceDir:     filepath.Clean(c.ServiceDir),
		DefinitionPath: filepath.Join(c.ServiceDir, definition),
	}, nil
}

// Layout resolves the stable paths for this backend configuration without
// touching the filesystem. Installation and lifecycle callers use the same
// resolver so the service definition cannot drift from the daemon layout.
func (c BackendConfig) Layout() (BackendLayout, error) {
	return c.layout()
}

func sameOrNested(parent, child string) bool {
	parent, _ = filepath.Abs(parent)
	child, _ = filepath.Abs(child)
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

func (c BackendConfig) serviceConfig(layout BackendLayout) Config {
	return Config{
		Platform:    effectivePlatform(c.Platform),
		Executable:  layout.DaemonPath,
		Root:        layout.InstallRoot,
		DataRoot:    layout.DataRoot,
		IPCRoot:     layout.IPCRoot,
		Port:        effectivePort(c),
		KeyProvider: effectiveKeyProvider(c.KeyProvider),
		UserID:      c.UserID,
	}
}

func effectivePlatform(platform string) string {
	platform = normalizePlatform(platform)
	if platform == "" {
		return runtime.GOOS
	}
	return platform
}

// ServiceConfig converts the backend layout into the service-definition
// configuration used by the lifecycle SDK.
func (c BackendConfig) ServiceConfig() (Config, error) {
	layout, err := c.layout()
	if err != nil {
		return Config{}, err
	}
	return c.serviceConfig(layout), nil
}

// Install copies the backend daemon, registry, and reusable Package drivers
// into the stable layout and registers the OS service. Existing installations
// are rejected; use Upgrade for an explicit replacement.
func Install(ctx context.Context, c BackendConfig) (BackendInstallResult, error) {
	if err := validateNativeConfig(c); err != nil {
		return BackendInstallResult{}, err
	}
	layout, err := c.layout()
	if err != nil {
		return BackendInstallResult{}, err
	}
	if _, err := os.Stat(filepath.Join(layout.InstallRoot, ".xallet-install.json")); err == nil {
		return BackendInstallResult{}, errors.New("Xallet backend is already installed; use service upgrade")
	}
	if err := copyBackendArtifacts(c, layout, false); err != nil {
		return BackendInstallResult{}, err
	}
	if err := prepareRuntimeRoots(layout); err != nil {
		return BackendInstallResult{}, err
	}
	if err := prepareServiceDirectory(layout.ServiceDir); err != nil {
		return BackendInstallResult{}, err
	}
	if err := writeManifest(c, layout); err != nil {
		return BackendInstallResult{}, err
	}
	_, err = RegisterWithOptions(ctx, c.serviceConfig(layout), layout.ServiceDir, RegisterOptions{ReplaceLegacy: c.ReplaceLegacy})
	if err != nil {
		return BackendInstallResult{Layout: layout, Version: effectiveVersion(c), Service: ServiceName(c.Platform)}, err
	}
	return BackendInstallResult{Layout: layout, Version: effectiveVersion(c), Installed: true, Service: ServiceName(c.Platform), StatePreserved: true}, nil
}

// Upgrade replaces only backend-owned installation artifacts, preserving the
// data root. If the service was active, it is stopped before replacement and
// started again after the new artifacts are committed.
func Upgrade(ctx context.Context, c BackendConfig) (BackendInstallResult, error) {
	if err := validateNativeConfig(c); err != nil {
		return BackendInstallResult{}, err
	}
	layout, err := c.layout()
	if err != nil {
		return BackendInstallResult{}, err
	}
	manifest, err := readManifest(layout.InstallRoot)
	if err != nil {
		return BackendInstallResult{}, fmt.Errorf("read backend installation: %w", err)
	}
	if manifest.InstallRoot != layout.InstallRoot || manifest.DataRoot != layout.DataRoot ||
		(manifest.Platform != "" && manifest.Platform != effectivePlatform(c.Platform)) ||
		(manifest.ServiceDir != "" && manifest.ServiceDir != layout.ServiceDir) ||
		(manifest.IPCRoot != "" && manifest.IPCRoot != layout.IPCRoot) ||
		(manifest.MigratorRoot != "" && manifest.MigratorRoot != layout.MigratorRoot) ||
		(manifest.Port != 0 && manifest.Port != effectivePort(c)) ||
		(manifest.KeyProvider != "" && manifest.KeyProvider != effectiveKeyProvider(c.KeyProvider)) {
		return BackendInstallResult{}, errors.New("backend upgrade paths do not match the installed backend")
	}
	status, statusErr := Status(ctx, c.serviceConfig(layout), layout.ServiceDir)
	if statusErr != nil {
		return BackendInstallResult{}, statusErr
	}
	if !status.Installed {
		return BackendInstallResult{}, errors.New("backend service definition is not installed; use service install")
	}
	serviceConfig := c.serviceConfig(layout)
	if status.Active {
		if err := Stop(ctx, serviceConfig); err != nil {
			return BackendInstallResult{}, fmt.Errorf("stop backend before upgrade: %w", err)
		}
	}
	if err := copyBackendArtifacts(c, layout, true); err != nil {
		return BackendInstallResult{}, restartAfterUpgrade(ctx, serviceConfig, status.Active, err)
	}
	if err := prepareRuntimeRoots(layout); err != nil {
		return BackendInstallResult{}, restartAfterUpgrade(ctx, serviceConfig, status.Active, err)
	}
	if err := writeManifest(c, layout); err != nil {
		return BackendInstallResult{}, restartAfterUpgrade(ctx, serviceConfig, status.Active, err)
	}
	if status.Active {
		if err := Start(ctx, serviceConfig); err != nil {
			return BackendInstallResult{Layout: layout, Version: effectiveVersion(c), Upgraded: true, StatePreserved: true}, fmt.Errorf("backend upgraded but restart failed: %w", err)
		}
	}
	result := BackendInstallResult{Layout: layout, Version: effectiveVersion(c), Upgraded: true, Service: ServiceName(c.Platform), StatePreserved: true}
	if c.ReplaceLegacy && effectivePlatform(c.Platform) == "darwin" {
		if err := CleanupLegacy(ctx); err != nil {
			return result, fmt.Errorf("backend upgraded but legacy service cleanup failed: %w", err)
		}
	}
	return result, nil
}

func restartAfterUpgrade(ctx context.Context, config Config, wasActive bool, primary error) error {
	if !wasActive {
		return primary
	}
	if err := Start(ctx, config); err != nil {
		return fmt.Errorf("backend upgrade failed: %w; restoring service failed: %v", primary, err)
	}
	return fmt.Errorf("backend upgrade failed: %w; service was restored", primary)
}

func validateNativeConfig(c BackendConfig) error {
	platform := normalizePlatform(c.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform != runtime.GOOS {
		return errors.New("backend installation must target the current operating system")
	}
	if strings.TrimSpace(c.ArtifactDir) == "" || strings.TrimSpace(c.RegistryDir) == "" || strings.TrimSpace(c.PackagesDir) == "" || strings.TrimSpace(c.MigratorDir) == "" {
		return errors.New("backend installation requires artifact, registry, Package driver, and database migration Worker directories")
	}
	if !filepath.IsAbs(c.ArtifactDir) || !filepath.IsAbs(c.RegistryDir) || !filepath.IsAbs(c.PackagesDir) || !filepath.IsAbs(c.MigratorDir) {
		return errors.New("backend source directories must be absolute")
	}
	if strings.TrimSpace(c.ServiceDir) == "" {
		return errors.New("backend service directory is required")
	}
	return nil
}

func effectiveVersion(c BackendConfig) string {
	if value := strings.TrimSpace(c.Version); value != "" {
		return value
	}
	return "development"
}

func effectivePort(c BackendConfig) int {
	if c.Port == 0 {
		return 8090
	}
	return c.Port
}

func effectiveKeyProvider(value string) string {
	if strings.TrimSpace(value) == "" {
		return "platform"
	}
	return value
}

func prepareRuntimeRoots(layout BackendLayout) error {
	for _, root := range []string{layout.DataRoot, layout.IPCRoot} {
		if err := ensureManagedDirectory(root, 0o700); err != nil {
			return fmt.Errorf("create backend runtime root %s: %w", root, err)
		}
	}
	return nil
}

func prepareServiceDirectory(directory string) error {
	if err := ensureManagedDirectory(directory, 0o700); err != nil {
		return fmt.Errorf("create backend service directory: %w", err)
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("backend service directory must be a regular non-symlink directory")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0 {
		return errors.New("backend service directory must not be writable by other users")
	}
	return nil
}

func ensureManagedDirectory(directory string, mode os.FileMode) error {
	if info, err := os.Lstat(directory); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("directory must be a regular non-symlink directory")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(directory, mode); err != nil {
		return err
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("directory must be a regular non-symlink directory")
	}
	return nil
}

// ServiceName returns the OS supervisor identity for the backend service.
func ServiceName(platform string) string {
	switch normalizePlatform(platform) {
	case "darwin":
		return "com.xallet"
	case "windows":
		return "Xallet Runtime"
	default:
		return "xalletd.service"
	}
}

func definitionName(platform string) string {
	switch normalizePlatform(platform) {
	case "darwin":
		return "com.xallet.plist"
	case "windows":
		return "Xallet Runtime.xml"
	default:
		return "xalletd.service"
	}
}

func copyBackendArtifacts(c BackendConfig, layout BackendLayout, replace bool) error {
	daemonName := "xalletd"
	if normalizePlatform(c.Platform) == "windows" {
		daemonName += ".exe"
	}
	daemonSource := filepath.Join(c.ArtifactDir, daemonName)
	if err := requireRegularFile(daemonSource, true); err != nil {
		return fmt.Errorf("backend daemon: %w", err)
	}
	if err := requireDirectory(c.RegistryDir); err != nil {
		return fmt.Errorf("backend registry: %w", err)
	}
	if err := requireDirectory(c.PackagesDir); err != nil {
		return fmt.Errorf("Package drivers: %w", err)
	}
	if err := requireDirectory(c.MigratorDir); err != nil {
		return fmt.Errorf("database migration Worker: %w", err)
	}
	for _, source := range []string{c.ArtifactDir, c.RegistryDir, c.PackagesDir, c.MigratorDir} {
		if sameOrNested(source, layout.InstallRoot) {
			return errors.New("backend source directories cannot be the installation directory")
		}
	}
	if err := ensureManagedDirectory(layout.InstallRoot, 0o755); err != nil {
		return fmt.Errorf("create backend installation directory: %w", err)
	}
	if err := ensureManagedDirectory(filepath.Join(layout.InstallRoot, "bin"), 0o755); err != nil {
		return fmt.Errorf("create backend bin directory: %w", err)
	}
	if err := copyFileAtomic(daemonSource, layout.DaemonPath, replace); err != nil {
		return fmt.Errorf("install xalletd: %w", err)
	}
	if err := copyTree(c.RegistryDir, layout.RegistryRoot, replace); err != nil {
		return fmt.Errorf("install registry: %w", err)
	}
	if err := copyTree(c.PackagesDir, layout.PackagesRoot, replace); err != nil {
		return fmt.Errorf("install Package drivers: %w", err)
	}
	if err := copyTree(c.MigratorDir, layout.MigratorRoot, replace); err != nil {
		return fmt.Errorf("install database migration Worker: %w", err)
	}
	return nil
}

func requireDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("must be an existing non-symlink directory")
	}
	return nil
}

func requireRegularFile(path string, executable bool) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("must be an existing non-symlink regular file")
	}
	if executable && runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
		return errors.New("must be executable")
	}
	return nil
}

func copyTree(source, destination string, replace bool) error {
	if err := requireDirectory(source); err != nil {
		return err
	}
	if info, err := os.Lstat(destination); err == nil {
		if !replace {
			return errors.New("destination already exists; explicit upgrade is required")
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("destination must be a regular non-symlink directory")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(filepath.Dir(destination), ".xallet-install-tree-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if err := filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlinks are not allowed: %s", path)
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(staged, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported registry artifact: %s", path)
		}
		return copyFileAtomic(path, target, false)
	}); err != nil {
		return err
	}
	if !replace {
		if err := os.Rename(staged, destination); err != nil {
			return err
		}
		return nil
	}
	backup, err := os.MkdirTemp(filepath.Dir(destination), ".xallet-install-backup-*")
	if err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := os.Rename(destination, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, destination); err != nil {
		_ = os.Rename(backup, destination)
		return err
	}
	if err := os.RemoveAll(backup); err != nil {
		return fmt.Errorf("remove replaced backend tree: %w", err)
	}
	return nil
}

func copyFileAtomic(source, destination string, replace bool) error {
	if !replace {
		if _, err := os.Lstat(destination); err == nil {
			return errors.New("destination already exists; explicit upgrade is required")
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	sourceFile, err := os.Open(source)
	if err != nil {
		return err
	}
	defer sourceFile.Close()
	info, err := sourceFile.Stat()
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(destination), ".xallet-install-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := io.Copy(temporary, sourceFile); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Chmod(info.Mode().Perm()); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, destination); err != nil {
		if !replace || runtime.GOOS != "windows" {
			return err
		}
		if removeErr := os.Remove(destination); removeErr != nil {
			return err
		}
		return os.Rename(temporaryPath, destination)
	}
	return nil
}

func writeManifest(c BackendConfig, layout BackendLayout) error {
	daemonHash, err := sha256File(layout.DaemonPath)
	if err != nil {
		return err
	}
	manifest := installationManifest{
		Schema:       installationSchema,
		Version:      effectiveVersion(c),
		Platform:     effectivePlatform(c.Platform),
		InstallRoot:  layout.InstallRoot,
		DaemonPath:   layout.DaemonPath,
		RegistryRoot: layout.RegistryRoot,
		PackagesRoot: layout.PackagesRoot,
		MigratorRoot: layout.MigratorRoot,
		DataRoot:     layout.DataRoot,
		IPCRoot:      layout.IPCRoot,
		ServiceDir:   layout.ServiceDir,
		Port:         effectivePort(c),
		KeyProvider:  effectiveKeyProvider(c.KeyProvider),
		DaemonSHA256: daemonHash,
		InstalledAt:  time.Now().UTC().Format(time.RFC3339Nano),
	}
	payload, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	return copyBytesAtomic(payload, filepath.Join(layout.InstallRoot, ".xallet-install.json"), true, 0o600)
}

func copyBytesAtomic(payload []byte, destination string, replace bool, mode os.FileMode) error {
	if !replace {
		if _, err := os.Lstat(destination); err == nil {
			return errors.New("destination already exists")
		}
	}
	file, err := os.CreateTemp(filepath.Dir(destination), ".xallet-install-*")
	if err != nil {
		return err
	}
	temporaryPath := file.Name()
	defer os.Remove(temporaryPath)
	if err := file.Chmod(mode); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(payload); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, destination); err != nil {
		if !replace || runtime.GOOS != "windows" {
			return err
		}
		if removeErr := os.Remove(destination); removeErr != nil {
			return err
		}
		return os.Rename(temporaryPath, destination)
	}
	return nil
}

func sha256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func readManifest(installRoot string) (installationManifest, error) {
	payload, err := os.ReadFile(filepath.Join(installRoot, ".xallet-install.json"))
	if err != nil {
		return installationManifest{}, err
	}
	var manifest installationManifest
	if err := json.Unmarshal(payload, &manifest); err != nil {
		return installationManifest{}, err
	}
	if manifest.Schema != installationSchema || manifest.InstallRoot != filepath.Clean(installRoot) {
		return installationManifest{}, errors.New("invalid Xallet backend installation manifest")
	}
	return manifest, nil
}

// ReadBackendLayout returns the installed layout after verifying its marker.
func ReadBackendLayout(installRoot string) (BackendLayout, error) {
	manifest, err := readManifest(filepath.Clean(installRoot))
	if err != nil {
		return BackendLayout{}, err
	}
	return BackendLayout{
		InstallRoot:    manifest.InstallRoot,
		DaemonPath:     manifest.DaemonPath,
		RegistryRoot:   manifest.RegistryRoot,
		PackagesRoot:   manifest.PackagesRoot,
		MigratorRoot:   manifest.MigratorRoot,
		DataRoot:       manifest.DataRoot,
		IPCRoot:        manifest.IPCRoot,
		ServiceDir:     manifest.ServiceDir,
		DefinitionPath: filepath.Join(manifest.ServiceDir, definitionName(manifest.Platform)),
	}, nil
}

// Uninstall removes the registered backend artifacts and preserves the data
// root. The marker prevents deleting an arbitrary directory by mistake.
func Uninstall(ctx context.Context, c BackendConfig) (BackendInstallResult, error) {
	if err := validateNativeConfigForLifecycle(c); err != nil {
		return BackendInstallResult{}, err
	}
	layout, err := c.layout()
	if err != nil {
		return BackendInstallResult{}, err
	}
	manifest, err := readManifest(layout.InstallRoot)
	if err != nil {
		return BackendInstallResult{}, fmt.Errorf("read backend installation: %w", err)
	}
	if manifest.DataRoot != layout.DataRoot {
		return BackendInstallResult{}, errors.New("refusing to uninstall with a different data root")
	}
	if err := RemoveServiceAt(ctx, c.serviceConfig(layout), layout.ServiceDir); err != nil {
		return BackendInstallResult{}, err
	}
	if err := safeRemoveInstallRoot(layout.InstallRoot); err != nil {
		return BackendInstallResult{}, err
	}
	return BackendInstallResult{Layout: layout, Version: manifest.Version, StatePreserved: true}, nil
}

func validateNativeConfigForLifecycle(c BackendConfig) error {
	platform := normalizePlatform(c.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform != runtime.GOOS {
		return errors.New("backend service lifecycle must target the current operating system")
	}
	if strings.TrimSpace(c.ServiceDir) == "" {
		return errors.New("backend service directory is required")
	}
	return nil
}

func safeRemoveInstallRoot(root string) error {
	root, err := filepath.Abs(filepath.Clean(root))
	if err != nil || root == string(filepath.Separator) || root == "." {
		return errors.New("refusing to remove an unsafe backend installation root")
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("backend installation root is not a regular directory")
	}
	if filepath.Base(root) != "Backend" && filepath.Base(root) != "backend" {
		return errors.New("backend installation root is not a managed Backend directory")
	}
	return os.RemoveAll(root)
}

// SortedFiles is exposed for tests and future installer reporting.
func SortedFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type().IsRegular() {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files = append(files, rel)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}
