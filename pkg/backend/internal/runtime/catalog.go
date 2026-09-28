package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

type Catalog struct {
	loads            []Manifest
	registryEntries  []RegistryManifest
	pluginEntries    []PluginManifest
	extensionEntries []ExtensionManifest
	registrySource   string
	pluginTrust      RegistryTrustPolicy
}

func NewCatalog(loads []Manifest) Catalog {
	cloned := append([]Manifest(nil), loads...)
	for index := range cloned {
		if cloned[index].ServiceID == "" {
			cloned[index].ServiceID = cloned[index].ID
		}
		if cloned[index].ID == "" {
			cloned[index].ID = uuid.NewString()
		}
	}
	return Catalog{loads: cloned}
}

func NewCatalogFromRegistry(root string) (Catalog, error) {
	return NewCatalogFromSource(context.Background(), FilesystemRegistrySource{Root: root})
}

func newCatalogFromRegistryEntries(entries []RegistryManifest) (Catalog, error) {
	loads := make([]Manifest, 0, len(entries))
	serviceIDs := make(map[string]string, len(entries))
	for index, entry := range entries {
		manifest, err := registryToManifest(entry)
		if err != nil {
			return Catalog{}, fmt.Errorf("registry entry %d: %w", index, err)
		}
		if previous, exists := serviceIDs[manifest.ServiceID]; exists {
			return Catalog{}, fmt.Errorf("duplicate service id %q (already declared by %s)", manifest.ServiceID, previous)
		}
		serviceIDs[manifest.ServiceID] = manifest.ServiceID
		loads = append(loads, manifest)
	}
	catalog := NewCatalog(loads)
	catalog.registryEntries = append([]RegistryManifest(nil), entries...)
	return catalog, nil
}

// RegistryEntries returns the source documents used to construct this catalog.
// It is intended for registry API clients, not runtime reconciliation.
func (c Catalog) RegistryEntries() []RegistryManifest {
	return append([]RegistryManifest(nil), c.registryEntries...)
}

func (c Catalog) RegistrySource() string {
	return c.registrySource
}

func (c Catalog) ExtensionEntries() []ExtensionManifest {
	values := make([]ExtensionManifest, len(c.extensionEntries))
	copy(values, c.extensionEntries)
	return values
}

func (c Catalog) Extension(id string) (ExtensionManifest, bool) {
	for _, entry := range c.extensionEntries {
		if entry.ID == id {
			return entry, true
		}
	}
	return ExtensionManifest{}, false
}

func (c Catalog) List() []Manifest {
	return append([]Manifest(nil), c.loads...)
}

func (c Catalog) Get(id string) (Manifest, bool) {
	for _, load := range c.loads {
		if load.ID == id {
			return load, true
		}
	}
	return Manifest{}, false
}

func (c Catalog) GetByServiceID(serviceID string) (Manifest, bool) {
	for _, load := range c.loads {
		if load.ServiceID == serviceID {
			return load, true
		}
	}
	return Manifest{}, false
}

func (c Catalog) SetLoadID(serviceID, loadID string) bool {
	for index := range c.loads {
		if c.loads[index].ServiceID == serviceID {
			c.loads[index].ID = loadID
			return true
		}
	}
	return false
}

func (c Catalog) ForHost(host HostKind) []Manifest {
	var loads []Manifest
	for _, load := range c.loads {
		if target, ok := load.Hosts[host]; ok && target.Enabled {
			loads = append(loads, load)
		}
	}
	return loads
}

func (c Catalog) Hosts(active HostKind) []HostKind {
	seen := map[HostKind]bool{}
	if active != "" {
		seen[active] = true
	}
	for _, host := range []HostKind{HostDesktop, HostWebExtension, HostMobile} {
		seen[host] = true
	}
	for _, load := range c.loads {
		for host := range load.Hosts {
			seen[host] = true
		}
	}

	hosts := make([]HostKind, 0, len(seen))
	for host := range seen {
		hosts = append(hosts, host)
	}
	sort.Slice(hosts, func(i, j int) bool {
		leftPriority := hostPriority(hosts[i])
		rightPriority := hostPriority(hosts[j])
		if leftPriority == rightPriority {
			return hosts[i] < hosts[j]
		}
		return leftPriority < rightPriority
	})
	return hosts
}

type RegistryManifest struct {
	Schema       string                    `json:"$schema"`
	ID           string                    `json:"id"`
	Name         string                    `json:"name"`
	Version      string                    `json:"version"`
	Publisher    string                    `json:"publisher"`
	Summary      string                    `json:"summary"`
	Category     string                    `json:"category"`
	Capabilities []string                  `json:"capabilities"`
	Features     []string                  `json:"features"`
	Commands     []string                  `json:"commands"`
	Secrets      []Secret                  `json:"secrets"`
	Ports        []Port                    `json:"ports"`
	Health       *HealthCheck              `json:"health"`
	Restart      RestartPolicy             `json:"restart"`
	Runners      map[string]RegistryRunner `json:"runners"`
}

type RegistryRunner struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
	// Implementation selects the reusable Package that executes this runner.
	// Driver remains the provider-neutral execution shape (process, OCI, VM,
	// and so on); it is not a provider implementation.
	Implementation        string            `json:"implementation"`
	ImplementationVersion string            `json:"implementationVersion"`
	Supported             *bool             `json:"supported"`
	Message               string            `json:"message"`
	Action                string            `json:"action"`
	Provider              string            `json:"provider"`
	Component             string            `json:"component"`
	Project               string            `json:"project"`
	Command               string            `json:"command"`
	RemoveCommand         string            `json:"removeCommand"`
	RemoveArgs            []string          `json:"removeArgs"`
	CWD                   string            `json:"cwd"`
	Binary                string            `json:"binary"`
	Binaries              []string          `json:"binaries"`
	Approval              string            `json:"approval"`
	Args                  []string          `json:"args"`
	Env                   map[string]string `json:"env"`
	Detached              bool              `json:"detached"`
	TimeoutSeconds        int               `json:"timeoutSeconds"`
	Package               string            `json:"package"`
	// Manager optionally selects the native package-manager route used by a
	// package-install provisioning recipe. Empty or "host" delegates selection
	// to the selected Installer Manager Package.
	Manager string `json:"manager"`
	// Capability optionally asks the selected Installer Manager to resolve a
	// provider-neutral Builder capability into a native package recipe.
	Capability      string                       `json:"capability"`
	Permissions     []string                     `json:"permissions"`
	Run             map[string]LoadScriptVariant `json:"run"`
	Tasks           []LoadTask                   `json:"tasks"`
	Commands        []string                     `json:"commands"`
	UIPath          string                       `json:"uiPath"`
	Target          string                       `json:"target"`
	Files           map[string]string            `json:"files"`
	InstallCommand  string                       `json:"installCommand"`
	StartCommand    string                       `json:"startCommand"`
	PreviewPort     int                          `json:"previewPort"`
	Entry           string                       `json:"entry"`
	Image           string                       `json:"image"`
	PullPolicy      string                       `json:"pullPolicy"`
	Platform        string                       `json:"platform"`
	Build           *ImageBuildSpec              `json:"build"`
	Engine          EnginePlacement              `json:"engine"`
	Endpoints       map[string]EndpointSpec      `json:"endpoints"`
	Volumes         []VolumeSpec                 `json:"volumes"`
	Secrets         map[string]SecretReference   `json:"secrets"`
	Networks        []string                     `json:"networks"`
	Resources       ResourceSpec                 `json:"resources"`
	Devices         []DeviceSpec                 `json:"devices"`
	ContainerHealth *ContainerHealthSpec         `json:"containerHealth"`
	User            string                       `json:"user"`
	WorkingDir      string                       `json:"workingDir"`
	ReadOnly        bool                         `json:"readOnly"`
	Replicas        int                          `json:"replicas"`
	Hypervisor      VMHypervisor                 `json:"hypervisor"`
	Disk            string                       `json:"disk"`
	Graphics        string                       `json:"graphics"`
	GuestHealth     *GuestHealthSpec             `json:"guestHealth"`
	Snapshot        *VMSnapshotSpec              `json:"snapshot"`
	Model           json.RawMessage              `json:"model"`
	Endpoint        json.RawMessage              `json:"endpoint"`
	DevContainer    json.RawMessage              `json:"devcontainer"`
}

// Keep the package-private name available for focused catalog tests while the
// source contract uses the exported RegistryRunner type.
type registryRunner = RegistryRunner

func LoadRegistryManifests(root string) ([]Manifest, error) {
	entries, err := loadRegistryEntriesFromFilesystem(root)
	if err != nil {
		return nil, err
	}
	catalog, err := newCatalogFromRegistryEntries(entries)
	if err != nil {
		return nil, err
	}
	return catalog.List(), nil
}

func loadRegistryEntriesFromFilesystem(root string) ([]RegistryManifest, error) {
	matches := []string{}
	for _, pattern := range []string{"*.xallet.yaml", "*.xallet.yml"} {
		found, err := filepath.Glob(filepath.Join(root, "infra", "registry", "services", pattern))
		if err != nil {
			return nil, err
		}
		matches = append(matches, found...)
	}
	sort.Strings(matches)
	if len(matches) == 0 {
		return nil, fmt.Errorf("no Xallet registry manifests found under %s", filepath.Join(root, "infra", "registry", "services"))
	}

	entries := make([]RegistryManifest, 0, len(matches))
	for _, path := range matches {
		payload, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		entry, err := parseRegistryManifest(payload, path)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}

	return entries, nil
}

func parseRegistryManifest(payload []byte, source string) (RegistryManifest, error) {
	var document any
	if err := yaml.Unmarshal(payload, &document); err != nil {
		return RegistryManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return RegistryManifest{}, fmt.Errorf("%s: normalize YAML: %w", source, err)
	}
	var registry RegistryManifest
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&registry); err != nil {
		return RegistryManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	return registry, nil
}

func registryToManifest(registry RegistryManifest) (Manifest, error) {
	if registry.ID == "" || registry.Name == "" {
		return Manifest{}, fmt.Errorf("registry service requires id and name")
	}
	if !applicationNamePattern.MatchString(registry.ID) {
		return Manifest{}, fmt.Errorf("registry service id %q must match %s", registry.ID, applicationNamePattern)
	}
	if len(registry.Runners) == 0 {
		return Manifest{}, fmt.Errorf("registry service %s requires at least one runner", registry.ID)
	}
	for runnerID, runner := range registry.Runners {
		if err := validateRegistryRunner(runnerID, runner); err != nil {
			return Manifest{}, fmt.Errorf("registry service %s: %w", registry.ID, err)
		}
	}

	return Manifest{
		ServiceID:    registry.ID,
		Name:         registry.Name,
		Version:      registry.Version,
		Summary:      registry.Summary,
		Category:     registry.Category,
		Capabilities: registry.Capabilities,
		Features:     registry.Features,
		Secrets:      registry.Secrets,
		Ports:        registry.Ports,
		Health:       registry.Health,
		Restart:      registry.Restart,
		Hosts:        registryRunnersToHosts(registry.Runners),
	}, nil
}

func validateRegistryRunner(id string, runner RegistryRunner) error {
	switch DriverKind(runner.Driver) {
	case DriverKind("package"):
		return fmt.Errorf("package runner %s is unsupported; declare approved installation through an Organizer Item", id)
	case DriverOCI:
		if runner.PullPolicy != "" && runner.PullPolicy != "always" && runner.PullPolicy != "never" {
			return fmt.Errorf("OCI runner %s pullPolicy must be always or never", id)
		}
		if strings.TrimSpace(runner.Image) == "" {
			return fmt.Errorf("OCI runner %s requires image", id)
		}
		if strings.TrimSpace(string(runner.Engine.Pin)) == "" {
			return fmt.Errorf("OCI runner %s must explicitly set engine.pin", id)
		}
		if len(runner.Engine.Prefer) > 0 {
			return fmt.Errorf("OCI runner %s cannot combine explicit engine.pin with engine.prefer", id)
		}
		if runner.Build != nil {
			if strings.TrimSpace(runner.Build.Context) == "" {
				return fmt.Errorf("OCI runner %s build requires context", id)
			}
			if strings.TrimSpace(runner.Build.File) == "" {
				return fmt.Errorf("OCI runner %s build must explicitly name its Containerfile with build.file", id)
			}
		}
	case DriverVirtualMachine:
		if !validVMHypervisor(runner.Hypervisor) {
			return fmt.Errorf("virtual-machine runner %s hypervisor must be one of vz, qemu, lima, utm, deploy-command", id)
		}
		if strings.TrimSpace(runner.Image) == "" {
			return fmt.Errorf("virtual-machine runner %s requires a base image", id)
		}
		if runner.Hypervisor == HypervisorDeployCommand && strings.TrimSpace(runner.Command) == "" {
			return fmt.Errorf("virtual-machine runner %s deploy-command hypervisor requires a command", id)
		}
		if runner.Snapshot != nil && runner.Snapshot.Retention < 0 {
			return fmt.Errorf("virtual-machine runner %s snapshot retention cannot be negative", id)
		}
	case DriverDevContainer:
		if len(runner.DevContainer) == 0 {
			return fmt.Errorf("devcontainer runner %s requires a devcontainer block", id)
		}
		var dc DevContainerSpec
		if err := json.Unmarshal(runner.DevContainer, &dc); err != nil {
			return fmt.Errorf("devcontainer runner %s has an invalid devcontainer block: %w", id, err)
		}
		if strings.TrimSpace(dc.Image) == "" && dc.Build == nil {
			return fmt.Errorf("devcontainer runner %s requires devcontainer.image or devcontainer.build", id)
		}
		if dc.Build != nil {
			if strings.TrimSpace(dc.Build.Context) == "" {
				return fmt.Errorf("devcontainer runner %s build requires context", id)
			}
			if strings.TrimSpace(dc.Build.Dockerfile) == "" {
				return fmt.Errorf("devcontainer runner %s build must explicitly name its Dockerfile", id)
			}
		}
	case DriverScriptedLoad:
		if len(runner.Run) == 0 && len(runner.Tasks) == 0 {
			return fmt.Errorf("scripted-load runner %s requires run or tasks", id)
		}
	case DriverPackageInstall:
		if strings.TrimSpace(runner.Package) == "" && strings.TrimSpace(runner.Capability) == "" {
			return fmt.Errorf("package-install runner %s requires package or capability", id)
		}
		if capability := strings.ToLower(strings.TrimSpace(runner.Capability)); capability != "" &&
			!strings.HasPrefix(capability, "runtime.") && !strings.HasPrefix(capability, "build.") {
			return fmt.Errorf("package-install runner %s capability must be a runtime. or build. capability", id)
		}
		action := strings.ToLower(strings.TrimSpace(runner.Action))
		if action == "" {
			action = "install"
		}
		if action != "install" {
			return fmt.Errorf("package-install runner %s only supports action install", id)
		}
		if len(runner.Run) > 0 || len(runner.Tasks) > 0 {
			return fmt.Errorf("package-install runner %s cannot declare run or tasks; use the reusable Installer Manager Package", id)
		}
	}
	if strings.TrimSpace(runner.ImplementationVersion) != "" && strings.TrimSpace(runner.Implementation) == "" {
		return fmt.Errorf("runner %s specifies implementationVersion without an implementation Package", id)
	}
	if runnerRequiresImplementation(DriverKind(runner.Driver)) && strings.TrimSpace(runner.Implementation) == "" {
		return fmt.Errorf("runner %s requires an implementation Package", id)
	}
	return nil
}

// runnerRequiresImplementation identifies the service runner shapes whose
// mechanics must be supplied by a selected Package. Registry services remain
// declarative: the runner describes the neutral shape and implementation
// names the reusable Package that performs it. Link-facing runners are
// intentionally excluded because their implementation is selected by the
// Link peer rather than by a host provisioning Package.
func runnerRequiresImplementation(kind DriverKind) bool {
	switch kind {
	case DriverProcess, DriverScriptedLoad, DriverPackageInstall, DriverOCI, DriverDevContainer, DriverVirtualMachine, DriverDeployCommand:
		return true
	default:
		return false
	}
}

func validVMHypervisor(hypervisor VMHypervisor) bool {
	switch hypervisor {
	case HypervisorVirtualization, HypervisorQEMU, HypervisorLima, HypervisorUTM, HypervisorDeployCommand:
		return true
	default:
		return false
	}
}

func registryRunnersToHosts(runners map[string]RegistryRunner) map[HostKind]HostTarget {
	hosts := make(map[HostKind]HostTarget)
	keys := make([]string, 0, len(runners))
	for key := range runners {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		leftPriority := runnerPriority(keys[i])
		rightPriority := runnerPriority(keys[j])
		if leftPriority == rightPriority {
			return keys[i] < keys[j]
		}
		return leftPriority < rightPriority
	})

	for _, key := range keys {
		runner := runners[key]
		host, ok := hostForRunner(key, runner)
		if !ok {
			continue
		}
		if _, exists := hosts[host]; exists {
			continue
		}
		hosts[host] = HostTarget{
			Enabled: runnerEnabled(runner),
			Notes:   runner.Message,
			Driver:  driverForRunnerWithProvider(key, runner),
		}
	}

	return hosts
}

func runnerPriority(id string) int {
	return hostPriority(HostKind(id))
}

func hostPriority(host HostKind) int {
	switch host {
	case "local", HostDesktop:
		return 0
	case HostWebExtension:
		return 1
	case HostMobile:
		return 2
	default:
		return 10
	}
}

func hostForRunner(id string, runner RegistryRunner) (HostKind, bool) {
	switch {
	case id == "local" || id == "desktop":
		return HostDesktop, true
	case id == "web-extension" || runner.Driver == string(DriverExtensionSpoke) || runner.Driver == string(DriverWebContainer):
		return HostWebExtension, true
	case id == "mobile":
		return HostMobile, true
	case isDeployRunner(runner) || runner.Driver == string(DriverRemoteControl):
		return HostKind(id), true
	case runner.Driver == string(DriverOCI) || runner.Driver == string(DriverProcess) || runner.Driver == string(DriverVirtualMachine) || runner.Driver == string(DriverDevContainer) || runner.Driver == string(DriverScriptedLoad) || runner.Driver == string(DriverPackageInstall):
		return HostDesktop, true
	default:
		return "", false
	}
}

func runnerEnabled(runner RegistryRunner) bool {
	if runner.Supported != nil {
		return *runner.Supported
	}
	return runner.Driver != string(DriverRemoteControl)
}

func isDeployRunner(runner RegistryRunner) bool {
	return runner.Driver == string(DriverDeployCommand) || runner.Action == "deploy"
}

func driverForRunner(runner RegistryRunner) *Driver {
	return driverForRunnerWithProvider("", runner)
}

func driverForRunnerWithProvider(provider string, runner RegistryRunner) *Driver {
	if provider == "" {
		provider = runner.Provider
	}
	switch DriverKind(runner.Driver) {
	case DriverOCI:
		return &Driver{
			Kind: DriverOCI, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			Image:           runner.Image,
			PullPolicy:      runner.PullPolicy,
			Platform:        runner.Platform,
			Build:           runner.Build,
			Command:         runnerCommandBinary(runner),
			Args:            runnerCommandArgs(runner),
			Environment:     cloneStringMap(runner.Env),
			Engine:          cloneEnginePlacement(runner.Engine),
			Endpoints:       cloneEndpointSpecs(runner.Endpoints),
			Volumes:         append([]VolumeSpec(nil), runner.Volumes...),
			Secrets:         cloneSecretReferences(runner.Secrets),
			Networks:        append([]string(nil), runner.Networks...),
			Resources:       runner.Resources,
			Devices:         append([]DeviceSpec(nil), runner.Devices...),
			ContainerHealth: cloneContainerHealthSpec(runner.ContainerHealth),
			User:            runner.User,
			WorkingDir:      runner.WorkingDir,
			ReadOnly:        runner.ReadOnly,
			Replicas:        runner.Replicas,
		}
	case DriverProcess:
		return &Driver{
			Kind: DriverProcess, ImplementationPackage: runner.Implementation,
			Package: firstNonEmpty(runner.Implementation, runner.Package), TargetPackage: runner.Package,
			PluginVersion:  runner.ImplementationVersion,
			Command:        runnerCommandBinary(runner),
			Args:           runnerCommandArgs(runner),
			CWD:            runner.CWD,
			Action:         runner.Action,
			Environment:    cloneStringMap(runner.Env),
			Detached:       runner.Detached,
			TimeoutSeconds: runner.TimeoutSeconds,
		}
	case DriverExtensionSpoke:
		return &Driver{
			Kind:                  DriverExtensionSpoke,
			ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			Package: runner.Package, TargetPackage: runner.Package,
			Commands: runner.Commands,
		}
	case DriverWebContainer:
		return &Driver{
			Kind: DriverWebContainer, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			PreviewPort:    runner.PreviewPort,
			StartCommand:   runner.StartCommand,
			InstallCommand: runner.InstallCommand,
		}
	case DriverNodePod:
		return &Driver{
			Kind:  DriverNodePod,
			Entry: runner.Entry,
		}
	case DriverDeployCommand:
		return &Driver{
			Kind: DriverDeployCommand, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			Provider:      provider,
			Component:     runner.Component,
			Project:       runner.Project,
			Command:       runnerCommand(runner),
			CWD:           runner.CWD,
			RemoveCommand: runner.RemoveCommand,
			RemoveArgs:    append([]string(nil), runner.RemoveArgs...),
		}
	case DriverRemoteControl:
		reason := runner.Message
		if reason == "" {
			reason = "Use " + runner.Target + " for this runner."
		}
		return &Driver{Kind: DriverRemoteControl, Reason: reason}
	case DriverLinkContext:
		return &Driver{Kind: DriverLinkContext, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion, Commands: append([]string(nil), runner.Commands...)}
	case DriverVirtualMachine:
		return &Driver{
			Kind: DriverVirtualMachine, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			Image:       runner.Image,
			Hypervisor:  runner.Hypervisor,
			Disk:        runner.Disk,
			Graphics:    runner.Graphics,
			Command:     runner.Command,
			Environment: cloneStringMap(runner.Env),
			Endpoints:   cloneEndpointSpecs(runner.Endpoints),
			Volumes:     append([]VolumeSpec(nil), runner.Volumes...),
			Secrets:     cloneSecretReferences(runner.Secrets),
			Resources:   runner.Resources,
			GuestHealth: runner.GuestHealth,
			Snapshot:    runner.Snapshot,
			Replicas:    runner.Replicas,
		}
	case DriverDevContainer:
		dc := &DevContainerSpec{}
		if len(runner.DevContainer) > 0 {
			_ = json.Unmarshal(runner.DevContainer, dc)
		}
		return &Driver{
			Kind: DriverDevContainer, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			Platform:     runner.Platform,
			Engine:       cloneEnginePlacement(runner.Engine),
			Endpoints:    cloneEndpointSpecs(runner.Endpoints),
			DevContainer: dc,
		}
	case DriverScriptedLoad:
		return &Driver{
			Kind: DriverScriptedLoad, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			Package: firstNonEmpty(runner.Implementation, runner.Package), TargetPackage: runner.Package,
			Action: runner.Action, Binary: runner.Binary,
			Permissions: append([]string(nil), runner.Permissions...),
			Run:         cloneLoadScriptVariants(runner.Run), Tasks: append([]LoadTask(nil), runner.Tasks...),
		}
	case DriverPackageInstall:
		return &Driver{
			Kind: DriverPackageInstall, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
			Package: runner.Package, TargetPackage: runner.Package, Manager: runner.Manager, Capability: runner.Capability,
			Action: firstNonEmpty(strings.ToLower(strings.TrimSpace(runner.Action)), "install"), Binary: runner.Binary,
			Binaries: append([]string(nil), runner.Binaries...),
		}
	default:
		if isDeployRunner(runner) {
			return &Driver{
				Kind: DriverDeployCommand, ImplementationPackage: runner.Implementation, PluginVersion: runner.ImplementationVersion,
				Provider:      provider,
				Component:     runner.Component,
				Project:       runner.Project,
				Command:       runnerCommand(runner),
				CWD:           runner.CWD,
				RemoveCommand: runner.RemoveCommand,
				RemoveArgs:    append([]string(nil), runner.RemoveArgs...),
			}
		}
		return &Driver{Kind: DriverKind(runner.Driver)}
	}
}

func runnerCommandBinary(runner RegistryRunner) string {
	if runner.Binary != "" {
		return runner.Binary
	}
	fields := strings.Fields(runner.Command)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func runnerCommandArgs(runner RegistryRunner) []string {
	if runner.Binary != "" || len(runner.Args) > 0 {
		return runner.Args
	}
	fields := strings.Fields(runner.Command)
	if len(fields) < 2 {
		return nil
	}
	return fields[1:]
}

func runnerCommand(runner RegistryRunner) string {
	if runner.Command != "" {
		return runner.Command
	}
	if runner.Binary != "" {
		return strings.TrimSpace(runner.Binary + " " + strings.Join(runner.Args, " "))
	}
	return runner.Driver
}
