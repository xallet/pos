package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRegistryManifestsDecodesVirtualMachineRunner(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "infra", "registry", "services")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("create registry directory: %v", err)
	}
	payload := []byte(`
id: vm-service
name: VM Service
version: 0.1.0
summary: Native virtual machine manifest
category: test
capabilities:
  - virtual-machine
runners:
  local:
    driver: virtual-machine
    implementation: xallet.io/virtualizer-organizer
    hypervisor: vz
    image: xallet-vm/ubuntu:24.04
    disk: 40G
    graphics: vnc
    guestHealth:
      kind: ssh
      port: 22
    snapshot:
      enabled: true
      retention: 3
`)
	path := filepath.Join(directory, "vm-service.xallet.yaml")
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write VM manifest: %v", err)
	}

	manifests, err := LoadRegistryManifests(root)
	if err != nil {
		t.Fatalf("load VM registry: %v", err)
	}
	if len(manifests) != 1 {
		t.Fatalf("expected one manifest, got %d", len(manifests))
	}
	driver := manifests[0].Hosts[HostDesktop].Driver
	if driver == nil || driver.Kind != DriverVirtualMachine {
		t.Fatalf("unexpected VM driver: %+v", driver)
	}
	if driver.Hypervisor != HypervisorVirtualization || driver.Image != "xallet-vm/ubuntu:24.04" ||
		driver.Disk != "40G" || driver.Graphics != "vnc" {
		t.Fatalf("VM YAML fields were not decoded: %+v", driver)
	}
	if driver.GuestHealth == nil || driver.GuestHealth.Kind != "ssh" || driver.GuestHealth.Port != 22 {
		t.Fatalf("VM guest health was not decoded: %+v", driver.GuestHealth)
	}
	if driver.Snapshot == nil || !driver.Snapshot.Enabled || driver.Snapshot.Retention != 3 {
		t.Fatalf("VM snapshot was not decoded: %+v", driver.Snapshot)
	}
}

func TestLoadRegistryManifestsUsesCanonicalYAML(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "infra", "registry", "services")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("create registry directory: %v", err)
	}
	payload := []byte(`
id: yaml-service
name: YAML Service
version: 0.1.0
summary: Native YAML manifest
category: test
capabilities:
  - oci-container
runners:
  local:
    driver: oci
    implementation: xallet.io/oci-manager
    image: example/yaml:latest
    engine:
      pin: docker
    replicas: 2
    resources:
      cpus: "1.5"
      memory: 512m
    secrets:
      API_TOKEN:
        environment: YAML_SERVICE_TOKEN
        required: true
`)
	path := filepath.Join(directory, "yaml-service.xallet.yaml")
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write YAML manifest: %v", err)
	}

	manifests, err := LoadRegistryManifests(root)
	if err != nil {
		t.Fatalf("load YAML registry: %v", err)
	}
	if len(manifests) != 1 {
		t.Fatalf("expected one manifest, got %d", len(manifests))
	}
	driver := manifests[0].Hosts[HostDesktop].Driver
	if driver == nil || driver.Kind != DriverOCI || driver.Replicas != 2 {
		t.Fatalf("unexpected OCI driver: %+v", driver)
	}
	if driver.Resources.CPUs != "1.5" || driver.Secrets["API_TOKEN"].Environment != "YAML_SERVICE_TOKEN" {
		t.Fatalf("advanced YAML fields were not decoded: %+v", driver)
	}
}

func TestVirtualMachineRegistryRunnerValidation(t *testing.T) {
	tests := []struct {
		name   string
		runner registryRunner
		want   string
	}{
		{
			name:   "hypervisor",
			runner: registryRunner{Driver: "virtual-machine", Image: "xallet-vm/ubuntu:24.04"},
			want:   "hypervisor",
		},
		{
			name: "unsupported-hypervisor",
			runner: registryRunner{
				Driver:     "virtual-machine",
				Image:      "xallet-vm/ubuntu:24.04",
				Hypervisor: "virtualbox",
			},
			want: "hypervisor",
		},
		{
			name: "base-image",
			runner: registryRunner{
				Driver:     "virtual-machine",
				Hypervisor: HypervisorQEMU,
			},
			want: "base image",
		},
		{
			name: "negative-retention",
			runner: registryRunner{
				Driver:     "virtual-machine",
				Hypervisor: HypervisorQEMU,
				Image:      "xallet-vm/ubuntu:24.04",
				Snapshot:   &VMSnapshotSpec{Enabled: true, Retention: -1},
			},
			want: "retention",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateRegistryRunner("local", test.runner)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %s validation error, got %v", test.want, err)
			}
		})
	}
}

func TestValidVirtualMachineRunner(t *testing.T) {
	runner := registryRunner{
		Driver:         "virtual-machine",
		Implementation: "xallet.io/virtualizer-organizer",
		Image:          "xallet-vm/ubuntu:24.04",
		Hypervisor:     HypervisorVirtualization,
		Disk:           "40G",
		Graphics:       "headless",
		GuestHealth:    &GuestHealthSpec{Kind: "ssh", Port: 22},
		Snapshot:       &VMSnapshotSpec{Enabled: true, Retention: 3},
	}
	if err := validateRegistryRunner("local", runner); err != nil {
		t.Fatalf("valid virtual-machine runner rejected: %v", err)
	}
	driver := driverForRunner(runner)
	if driver == nil || driver.Kind != DriverVirtualMachine {
		t.Fatalf("unexpected VM driver: %+v", driver)
	}
	if driver.Hypervisor != HypervisorVirtualization || driver.Disk != "40G" || driver.Graphics != "headless" {
		t.Fatalf("VM runner fields not mapped: %+v", driver)
	}
	if driver.GuestHealth == nil || driver.GuestHealth.Kind != "ssh" || driver.Snapshot == nil || !driver.Snapshot.Enabled {
		t.Fatalf("VM guest health or snapshot not mapped: %+v", driver)
	}
	if host, ok := hostForRunner("local", runner); !ok || host != HostDesktop {
		t.Fatalf("VM runner should target desktop, got %q, %t", host, ok)
	}
}

func TestRegistryRunnerRequiresReusableImplementationForProvisioningShapes(t *testing.T) {
	for _, kind := range []DriverKind{DriverProcess, DriverScriptedLoad, DriverPackageInstall, DriverOCI, DriverDevContainer, DriverVirtualMachine, DriverDeployCommand} {
		runner := registryRunner{Driver: string(kind)}
		if kind == DriverOCI {
			runner.Image = "example/api:1"
			runner.Engine = EnginePlacement{Pin: EngineDocker}
		}
		if kind == DriverVirtualMachine {
			runner.Image = "xallet-vm/ubuntu:24.04"
			runner.Hypervisor = HypervisorQEMU
		}
		if kind == DriverDevContainer {
			runner.DevContainer = json.RawMessage(`{"image":"example/dev:1"}`)
		}
		if kind == DriverScriptedLoad {
			runner.Run = map[string]LoadScriptVariant{"linux": {Shell: LoadShellSH, Script: "true"}}
		}
		if kind == DriverPackageInstall {
			runner.Package = "jq"
		}
		if kind == DriverDeployCommand {
			runner.Command = "deploy"
		}
		err := validateRegistryRunner("local", runner)
		if err == nil || !strings.Contains(err.Error(), "requires an implementation Package") {
			t.Fatalf("%s runner should require an implementation Package, got %v", kind, err)
		}
	}
}

func TestPackageInstallRegistryRunnerUsesReusableInstallerManager(t *testing.T) {
	runner := registryRunner{
		Driver: "package-install", Implementation: "xallet.io/installer-manager", ImplementationVersion: "^0.1.0",
		Manager: "homebrew", Package: "jq", Binary: "jq", Action: "install",
	}
	if err := validateRegistryRunner("desktop", runner); err != nil {
		t.Fatalf("valid package-install runner rejected: %v", err)
	}
	driver := driverForRunner(runner)
	if driver == nil || driver.Kind != DriverPackageInstall {
		t.Fatalf("unexpected package-install driver: %+v", driver)
	}
	if driver.ImplementationPackage != "xallet.io/installer-manager" || driver.PluginVersion != "^0.1.0" ||
		driver.Manager != "homebrew" || driver.Package != "jq" || driver.TargetPackage != "jq" || driver.Binary != "jq" || driver.Action != "install" {
		t.Fatalf("package-install runner fields were not mapped: %+v", driver)
	}
	if host, ok := hostForRunner("desktop", runner); !ok || host != HostDesktop {
		t.Fatalf("package-install runner should target desktop, got %q, %t", host, ok)
	}
}

func TestPackageInstallRegistryRunnerCanResolveBuilderCapability(t *testing.T) {
	runner := registryRunner{
		Driver: "package-install", Implementation: "xallet.io/installer-manager",
		Manager: "host", Capability: "runtime.python", Binaries: []string{"python3", "python"},
	}
	if err := validateRegistryRunner("desktop", runner); err != nil {
		t.Fatalf("capability-driven package-install runner rejected: %v", err)
	}
	driver := driverForRunner(runner)
	if driver == nil || driver.Kind != DriverPackageInstall || driver.Capability != "runtime.python" ||
		driver.Package != "" || len(driver.Binaries) != 2 || driver.Binaries[0] != "python3" {
		t.Fatalf("capability-driven package-install runner was not mapped: %+v", driver)
	}
}

func TestLoadRegistryManifestsDecodesPackageInstallRunner(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "infra", "registry", "services")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("create registry directory: %v", err)
	}
	payload := []byte(`
id: xallet.host.jq
name: jq Builder Package
version: 0.1.0
summary: Make jq available to Pocket Items that require it.
capabilities:
  - runtime.jq
runners:
  desktop:
    driver: package-install
    implementation: xallet.io/installer-manager
    manager: host
    package: jq
    binary: jq
`)
	path := filepath.Join(directory, "jq.xallet.yaml")
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write package-install manifest: %v", err)
	}

	manifests, err := LoadRegistryManifests(root)
	if err != nil {
		t.Fatalf("load package-install registry: %v", err)
	}
	if len(manifests) != 1 {
		t.Fatalf("expected one manifest, got %d", len(manifests))
	}
	driver := manifests[0].Hosts[HostDesktop].Driver
	if driver == nil || driver.Kind != DriverPackageInstall || driver.ImplementationPackage != "xallet.io/installer-manager" ||
		driver.Manager != "host" || driver.Package != "jq" || driver.Binary != "jq" || driver.Action != "install" {
		t.Fatalf("package-install YAML fields were not decoded: %+v", driver)
	}
}

func TestPackageInstallRegistryRunnerRejectsShellOrNonInstallActions(t *testing.T) {
	base := registryRunner{Driver: "package-install", Implementation: "xallet.io/installer-manager", Package: "jq"}
	for name, runner := range map[string]registryRunner{
		"non-install action": func() registryRunner {
			value := base
			value.Action = "remove"
			return value
		}(),
		"shell tasks": func() registryRunner {
			value := base
			value.Tasks = []LoadTask{{ID: "shell", Action: LoadTaskShellScript}}
			return value
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateRegistryRunner("desktop", runner); err == nil {
				t.Fatal("expected package-install validation error")
			}
		})
	}
}

func TestRegistryRunnerSelectsReusableImplementationPackage(t *testing.T) {
	runner := registryRunner{
		Driver: "process", Implementation: "xallet.io/process-runner", ImplementationVersion: "^0.1.0",
		Package: "package:service/example", Binary: "example", Command: "example --serve",
	}
	driver := driverForRunner(runner)
	if driver == nil || driver.Kind != DriverProcess {
		t.Fatalf("unexpected process driver: %+v", driver)
	}
	if driver.ImplementationPackage != "xallet.io/process-runner" || driver.PluginVersion != "^0.1.0" {
		t.Fatalf("runner implementation was not mapped: %+v", driver)
	}
	if driver.Package != "xallet.io/process-runner" || driver.TargetPackage != "package:service/example" {
		t.Fatalf("execution and target Packages were conflated: %+v", driver)
	}
}

func TestOCIRegistryRunnerRequiresExplicitEngineAndContainerfile(t *testing.T) {
	tests := []struct {
		name   string
		runner registryRunner
		want   string
	}{
		{
			name:   "engine",
			runner: registryRunner{Driver: "oci", Image: "example/api:1"},
			want:   "engine.pin",
		},
		{
			name: "containerfile",
			runner: registryRunner{
				Driver: "oci",
				Image:  "example/api:1",
				Engine: EnginePlacement{Pin: EngineDocker},
				Build:  &ImageBuildSpec{Context: "loads/api"},
			},
			want: "build.file",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateRegistryRunner("local", test.runner)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %s validation error, got %v", test.want, err)
			}
		})
	}
}

func TestApplicationPlannerAcceptsRegisteredCustomEngineID(t *testing.T) {
	spec := PocketSpec{
		Name: "custom-oci",
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1",
				Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineID("crun-host")},
				},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, []EngineInventory{{
		EngineID:     EngineID("crun-host"),
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci"},
	}})
	if err != nil {
		t.Fatalf("plan custom OCI adapter: %v", err)
	}
	if plan.Items[0].EngineID != EngineID("crun-host") {
		t.Fatalf("unexpected custom engine placement: %+v", plan.Items[0])
	}
}

func TestLoadRegistryManifestsRejectsLegacyJSONOnlyRegistry(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "infra", "registry", "services")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("create registry directory: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(directory, "legacy.xallet.json"),
		[]byte(`{"id":"legacy","name":"Legacy","runners":{"local":{"driver":"process"}}}`),
		0o644,
	); err != nil {
		t.Fatalf("write legacy manifest: %v", err)
	}
	if _, err := LoadRegistryManifests(root); err == nil {
		t.Fatal("expected JSON-only registry to be rejected after YAML migration")
	}
}

func TestRepositoryRegistryManifestsAreValid(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	manifests, err := LoadRegistryManifests(root)
	if err != nil {
		t.Fatalf("load repository registry: %v", err)
	}
	providerFound := false
	ociProviderFound := false
	for _, manifest := range manifests {
		for host, target := range manifest.Hosts {
			if target.Driver == nil || !runnerRequiresImplementation(target.Driver.Kind) {
				continue
			}
			if strings.TrimSpace(target.Driver.ImplementationPackage) == "" {
				t.Errorf("service %s runner %s has no reusable implementation Package", manifest.ServiceID, host)
			}
		}
		switch manifest.ServiceID {
		case "jangolova.engine-provider":
			providerFound = true
		case "jangolova.engine-provider.oci":
			providerFound = true
			target := manifest.Hosts[HostDesktop]
			if target.Driver != nil && target.Driver.Kind == DriverOCI &&
				target.Driver.Image == "jangolova/engine-runtime:latest" &&
				containsString(manifest.Capabilities, defaultEngineProviderCapability) {
				for _, secret := range target.Driver.Secrets {
					if secret.Purpose == engineProviderBearerPurpose {
						ociProviderFound = true
					}
				}
			}
		}
	}
	if !providerFound || !ociProviderFound {
		t.Fatalf("repository registry provider manifests are incomplete: provider=%t oci=%t", providerFound, ociProviderFound)
	}
}
