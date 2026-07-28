package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Catalog struct {
	workloads []Manifest
}

func NewCatalog(workloads []Manifest) Catalog {
	return Catalog{workloads: append([]Manifest(nil), workloads...)}
}

func NewCatalogFromRegistry(root string) (Catalog, error) {
	workloads, err := LoadRegistryManifests(root)
	if err != nil {
		return Catalog{}, err
	}
	return NewCatalog(workloads), nil
}

func (c Catalog) List() []Manifest {
	return append([]Manifest(nil), c.workloads...)
}

func (c Catalog) Get(id string) (Manifest, bool) {
	for _, workload := range c.workloads {
		if workload.ID == id {
			return workload, true
		}
	}
	return Manifest{}, false
}

func (c Catalog) ForHost(host HostKind) []Manifest {
	var workloads []Manifest
	for _, workload := range c.workloads {
		if target, ok := workload.Hosts[host]; ok && target.Enabled {
			workloads = append(workloads, workload)
		}
	}
	return workloads
}

func (c Catalog) Hosts(active HostKind) []HostKind {
	seen := map[HostKind]bool{}
	if active != "" {
		seen[active] = true
	}
	for _, host := range []HostKind{HostDesktop, HostWebExtension, HostMobile} {
		seen[host] = true
	}
	for _, workload := range c.workloads {
		for host := range workload.Hosts {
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

type registryManifest struct {
	ID           string                    `json:"id"`
	Name         string                    `json:"name"`
	Version      string                    `json:"version"`
	Summary      string                    `json:"summary"`
	Category     string                    `json:"category"`
	Capabilities []string                  `json:"capabilities"`
	Features     []string                  `json:"features"`
	Secrets      []Secret                  `json:"secrets"`
	Ports        []Port                    `json:"ports"`
	Health       *HealthCheck              `json:"health"`
	Restart      RestartPolicy             `json:"restart"`
	Runners      map[string]registryRunner `json:"runners"`
}

type registryRunner struct {
	Name           string            `json:"name"`
	Driver         string            `json:"driver"`
	Supported      *bool             `json:"supported"`
	Message        string            `json:"message"`
	Action         string            `json:"action"`
	Command        string            `json:"command"`
	CWD            string            `json:"cwd"`
	Binary         string            `json:"binary"`
	Args           []string          `json:"args"`
	Env            map[string]string `json:"env"`
	Detached       bool              `json:"detached"`
	TimeoutSeconds int               `json:"timeoutSeconds"`
	ComposeFile    string            `json:"composeFile"`
	Services       []string          `json:"services"`
	Profiles       []string          `json:"profiles"`
	Package        string            `json:"package"`
	Permissions    []string          `json:"permissions"`
	Commands       []string          `json:"commands"`
	Target         string            `json:"target"`
	Files          map[string]string `json:"files"`
	InstallCommand string            `json:"installCommand"`
	StartCommand   string            `json:"startCommand"`
	PreviewPort    int               `json:"previewPort"`
	Entry          string            `json:"entry"`
}

func LoadRegistryManifests(root string) ([]Manifest, error) {
	matches, err := filepath.Glob(filepath.Join(root, "registry", "services", "*.xallet.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	if len(matches) == 0 {
		return nil, fmt.Errorf("no Xallet registry manifests found under %s", filepath.Join(root, "registry", "services"))
	}

	workloads := make([]Manifest, 0, len(matches))
	for _, path := range matches {
		payload, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		var registry registryManifest
		if err := json.Unmarshal(payload, &registry); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		manifest, err := registryToManifest(registry)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		workloads = append(workloads, manifest)
	}

	return workloads, nil
}

func registryToManifest(registry registryManifest) (Manifest, error) {
	if registry.ID == "" || registry.Name == "" {
		return Manifest{}, fmt.Errorf("registry service requires id and name")
	}
	if len(registry.Runners) == 0 {
		return Manifest{}, fmt.Errorf("registry service %s requires at least one runner", registry.ID)
	}

	return Manifest{
		ID:           registry.ID,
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

func registryRunnersToHosts(runners map[string]registryRunner) map[HostKind]HostTarget {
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
			Driver:  driverForRunner(runner),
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

func hostForRunner(id string, runner registryRunner) (HostKind, bool) {
	switch {
	case id == "local" || id == "desktop":
		return HostDesktop, true
	case id == "web-extension" || runner.Driver == string(DriverExtensionSpoke) || runner.Driver == string(DriverWebContainer):
		return HostWebExtension, true
	case id == "mobile":
		return HostMobile, true
	case isDeployRunner(runner) || runner.Driver == string(DriverRemoteControl):
		return HostKind(id), true
	case runner.Driver == string(DriverCompose) || runner.Driver == string(DriverProcess):
		return HostDesktop, true
	default:
		return "", false
	}
}

func runnerEnabled(runner registryRunner) bool {
	if runner.Supported != nil {
		return *runner.Supported
	}
	return runner.Driver != string(DriverRemoteControl)
}

func isDeployRunner(runner registryRunner) bool {
	return runner.Driver == string(DriverDeployCommand) ||
		strings.HasSuffix(runner.Driver, "-worker") ||
		runner.Driver == "vercel" ||
		runner.Action == "deploy"
}

func driverForRunner(runner registryRunner) *Driver {
	switch DriverKind(runner.Driver) {
	case DriverCompose:
		composeFile := runner.ComposeFile
		if composeFile == "" {
			composeFile = "docker-compose.yml"
		}
		return &Driver{
			Kind:        DriverCompose,
			ComposeFile: composeFile,
			Services:    runner.Services,
			Profiles:    runner.Profiles,
		}
	case DriverProcess:
		return &Driver{
			Kind:           DriverProcess,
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
			Kind:     DriverExtensionSpoke,
			Package:  runner.Package,
			Commands: runner.Commands,
		}
	case DriverWebContainer:
		return &Driver{
			Kind:           DriverWebContainer,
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
			Kind:    DriverDeployCommand,
			Command: runnerCommand(runner),
			CWD:     runner.CWD,
		}
	case DriverRemoteControl:
		reason := runner.Message
		if reason == "" {
			reason = "Use " + runner.Target + " for this runner."
		}
		return &Driver{Kind: DriverRemoteControl, Reason: reason}
	default:
		if isDeployRunner(runner) {
			return &Driver{
				Kind:    DriverDeployCommand,
				Command: runnerCommand(runner),
				CWD:     runner.CWD,
			}
		}
		return &Driver{Kind: DriverKind(runner.Driver)}
	}
}

func runnerCommandBinary(runner registryRunner) string {
	if runner.Binary != "" {
		return runner.Binary
	}
	fields := strings.Fields(runner.Command)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func runnerCommandArgs(runner registryRunner) []string {
	if runner.Binary != "" || len(runner.Args) > 0 {
		return runner.Args
	}
	fields := strings.Fields(runner.Command)
	if len(fields) < 2 {
		return nil
	}
	return fields[1:]
}

func runnerCommand(runner registryRunner) string {
	if runner.Command != "" {
		return runner.Command
	}
	if runner.Binary != "" {
		return strings.TrimSpace(runner.Binary + " " + strings.Join(runner.Args, " "))
	}
	return runner.Driver
}
