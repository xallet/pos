package runtimeinstall

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCopyBackendArtifactsAndManifest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses Unix executable permissions")
	}
	root := t.TempDir()
	artifacts := filepath.Join(root, "artifacts")
	registry := filepath.Join(root, "registry")
	packages := filepath.Join(root, "packages")
	migrator := filepath.Join(root, "database-migrator")
	installRoot := filepath.Join(root, "Backend")
	dataRoot := filepath.Join(root, "State")
	ipcRoot := filepath.Join(root, "IPC")
	serviceDir := filepath.Join(root, "services")
	for _, directory := range []string{artifacts, registry, packages, migrator, serviceDir} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	daemon := filepath.Join(artifacts, "xalletd")
	if err := os.WriteFile(daemon, []byte("daemon-v1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(registry, "service.xallet.yaml"), []byte("id: service-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packages, "worker-driver"), []byte("driver-v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(migrator, "worker"), []byte("migrator-v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := BackendConfig{
		Platform: runtime.GOOS, ArtifactDir: artifacts, RegistryDir: registry,
		PackagesDir: packages, MigratorDir: migrator, InstallRoot: installRoot, DataRoot: dataRoot,
		IPCRoot: ipcRoot, ServiceDir: serviceDir, Port: 18090,
		KeyProvider: "platform", Version: "v1",
	}
	layout, err := c.Layout()
	if err != nil {
		t.Fatal(err)
	}
	if err := copyBackendArtifacts(c, layout, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layout.PackagesRoot, "removed-driver"), []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := prepareRuntimeRoots(layout); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(c, layout); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		layout.DaemonPath: "daemon-v1",
		filepath.Join(layout.RegistryRoot, "service.xallet.yaml"): "id: service-v1\n",
		filepath.Join(layout.PackagesRoot, "worker-driver"):       "driver-v1",
		filepath.Join(layout.MigratorRoot, "worker"):              "migrator-v1",
	} {
		value, err := os.ReadFile(path)
		if err != nil || string(value) != want {
			t.Fatalf("installed %s = %q, %v", path, value, err)
		}
	}
	if _, err := os.Stat(filepath.Join(layout.DataRoot, ".")); err != nil {
		t.Fatal("data root was not prepared")
	}
	installed, err := ReadBackendLayout(installRoot)
	if err != nil {
		t.Fatal(err)
	}
	if installed.ServiceDir != serviceDir || installed.DefinitionPath != filepath.Join(serviceDir, definitionName(runtime.GOOS)) || installed.DataRoot != dataRoot || installed.IPCRoot != ipcRoot || installed.MigratorRoot != layout.MigratorRoot {
		t.Fatalf("installed layout lost paths: %+v", installed)
	}

	if err := os.WriteFile(daemon, []byte("daemon-v2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := copyBackendArtifacts(c, layout, true); err != nil {
		t.Fatal(err)
	}
	value, err := os.ReadFile(layout.DaemonPath)
	if err != nil || string(value) != "daemon-v2" {
		t.Fatalf("upgrade did not replace daemon: %q, %v", value, err)
	}
	if _, err := os.Stat(filepath.Join(layout.PackagesRoot, "removed-driver")); !os.IsNotExist(err) {
		t.Fatal("upgrade retained a stale Package driver")
	}
}

func TestCopyBackendArtifactsRequiresExplicitReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses Unix executable permissions")
	}
	root := t.TempDir()
	artifacts := filepath.Join(root, "artifacts")
	registry := filepath.Join(root, "registry")
	packages := filepath.Join(root, "packages")
	migrator := filepath.Join(root, "database-migrator")
	for _, directory := range []string{artifacts, registry, packages, migrator} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(artifacts, "xalletd"), []byte("daemon"), 0o700); err != nil {
		t.Fatal(err)
	}
	c := BackendConfig{
		Platform: runtime.GOOS, ArtifactDir: artifacts, RegistryDir: registry,
		PackagesDir: packages, InstallRoot: filepath.Join(root, "Backend"),
		MigratorDir: migrator, DataRoot: filepath.Join(root, "State"), IPCRoot: filepath.Join(root, "IPC"),
		ServiceDir: filepath.Join(root, "services"),
	}
	layout, err := c.Layout()
	if err != nil {
		t.Fatal(err)
	}
	if err := copyBackendArtifacts(c, layout, false); err != nil {
		t.Fatal(err)
	}
	if err := copyBackendArtifacts(c, layout, false); err == nil {
		t.Fatal("second artifact copy did not require explicit replacement")
	}
}
