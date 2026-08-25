// Package ociruntime contains the provider-side OCI command adapter used by
// the standalone OCI Manager Package and the explicit development fallback.
//
// It owns Docker, Podman, and Apple Container command construction and output
// projection. The Xallet kernel consumes only the typed OCI protocol.
package ociruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"

	ociProtocol "github.com/akive/xallet/backend/protocol/oci"
	"github.com/akive/xallet/backend/sdk/ociprobe"
)

type CommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type InputCommandRunner interface {
	RunInput(context.Context, []byte, string, ...string) ([]byte, error)
}

type EnvironmentCommandRunner interface {
	RunEnvironment(context.Context, map[string]string, string, ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}

func (ExecCommandRunner) RunInput(ctx context.Context, input []byte, binary string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, binary, args...)
	command.Stdin = bytes.NewReader(input)
	return command.CombinedOutput()
}

func (ExecCommandRunner) RunEnvironment(ctx context.Context, environment map[string]string, binary string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, binary, args...)
	command.Env = os.Environ()
	for key, value := range environment {
		command.Env = append(command.Env, key+"="+value)
	}
	return command.CombinedOutput()
}

type Config struct {
	Runner CommandRunner
	OS     string
	Arch   string
}

type Executor struct {
	config Config
}

func New(config Config) Executor {
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	if strings.TrimSpace(config.OS) == "" {
		config.OS = runtime.GOOS
	}
	if strings.TrimSpace(config.Arch) == "" {
		config.Arch = runtime.GOARCH
	}
	return Executor{config: config}
}

func DefaultBinaryFor(engineID string) string {
	switch strings.ToLower(strings.TrimSpace(engineID)) {
	case "docker":
		return "docker"
	case "podman":
		return "podman"
	case "apple-container":
		return "container"
	default:
		return ""
	}
}

func (e Executor) Execute(parent context.Context, input ociProtocol.Request, binary string, secrets map[string]string) (ociProtocol.Response, error) {
	base := ociProtocol.Response{Protocol: ociProtocol.Version, RequestID: input.RequestID, OK: true}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	switch input.Operation {
	case ociProtocol.OperationProbe:
		engine, err := e.probe(ctx, binary, input.EngineID)
		base.Engine = &engine
		return base, err
	case ociProtocol.OperationPull:
		return base, e.pull(ctx, binary, input)
	case ociProtocol.OperationBuild:
		return base, e.build(ctx, binary, input)
	case ociProtocol.OperationCreate:
		return e.create(ctx, binary, input, secrets)
	case ociProtocol.OperationStart:
		return base, e.start(ctx, binary, input)
	case ociProtocol.OperationStop:
		return base, e.stop(ctx, binary, input)
	case ociProtocol.OperationRemove:
		return base, e.remove(ctx, binary, input)
	case ociProtocol.OperationLogs:
		logs, err := e.logs(ctx, binary, input)
		base.Logs = logs
		return base, err
	case ociProtocol.OperationInspect:
		state, err := e.inspect(ctx, binary, input)
		base.State = &state
		return base, err
	case ociProtocol.OperationEnsureNetwork:
		return base, e.ensureNetwork(ctx, binary, input)
	case ociProtocol.OperationConnectNetwork:
		return base, e.connectNetwork(ctx, binary, input)
	case ociProtocol.OperationRemoveNetwork:
		return base, e.removeNetwork(ctx, binary, input)
	case ociProtocol.OperationEnsureVolume:
		return base, e.ensureVolume(ctx, binary, input)
	case ociProtocol.OperationRemoveVolume:
		return base, e.removeVolume(ctx, binary, input)
	case ociProtocol.OperationExec:
		output, err := e.exec(ctx, binary, input)
		base.Output = output
		return base, err
	case ociProtocol.OperationStats:
		stats, err := e.stats(ctx, binary, input)
		base.Stats = stats
		return base, err
	case ociProtocol.OperationEvents:
		output, err := e.events(ctx, binary, input)
		base.Output = output
		return base, err
	case ociProtocol.OperationPruneImages:
		output, err := e.pruneImages(ctx, binary)
		base.Output = output
		return base, err
	case ociProtocol.OperationPruneVolumes:
		output, err := e.pruneVolumes(ctx, binary)
		base.Output = output
		return base, err
	case ociProtocol.OperationLogin:
		return base, e.login(ctx, binary, input, secrets)
	case ociProtocol.OperationListContainers:
		items, err := e.listContainers(ctx, binary, input.EngineID, true)
		base.Items = items
		return base, err
	case ociProtocol.OperationListObservedContainers:
		items, err := e.listContainers(ctx, binary, input.EngineID, false)
		base.Items = items
		return base, err
	case ociProtocol.OperationListNetworks:
		items, err := e.listNetworks(ctx, binary, input.EngineID, true)
		base.Items = items
		return base, err
	case ociProtocol.OperationListObservedNetworks:
		items, err := e.listNetworks(ctx, binary, input.EngineID, false)
		base.Items = items
		return base, err
	case ociProtocol.OperationListVolumes:
		items, err := e.listVolumes(ctx, binary, input.EngineID, true)
		base.Items = items
		return base, err
	case ociProtocol.OperationListObservedVolumes:
		items, err := e.listVolumes(ctx, binary, input.EngineID, false)
		base.Items = items
		return base, err
	case ociProtocol.OperationListPocketContainers:
		items, err := e.listPocketContainers(ctx, binary, input)
		base.Items = items
		return base, err
	default:
		return base, fmt.Errorf("unsupported OCI operation %q", input.Operation)
	}
}

func (e Executor) probe(ctx context.Context, binary, engineID string) (ociProtocol.EngineObservation, error) {
	return ociprobe.New(ociprobe.Config{Runner: e.config.Runner, OS: e.config.OS, Arch: e.config.Arch}).Observe(ctx, engineID, binary), nil
}

func (e Executor) pull(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.Image == "" {
		return errors.New("image is required")
	}
	args := []string{"pull"}
	if input.Platform != "" {
		args = append(args, "--platform", input.Platform)
	}
	if input.EngineID == "apple-container" {
		args = []string{"image", "pull", "--progress", "plain"}
		if input.Platform != "" {
			args = append(args, "--platform", input.Platform)
		}
	}
	args = append(args, input.Image)
	return e.run(ctx, binary, nil, args...)
}

func (e Executor) build(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.Image == "" || input.Build == nil || input.Build.Context == "" {
		return errors.New("build image and context are required")
	}
	args := []string{"build", "--tag", input.Image, "--label", "co.xallet.managed=true"}
	if input.Build.File != "" {
		args = append(args, "--file", input.Build.File)
	}
	if input.Build.Target != "" {
		args = append(args, "--target", input.Build.Target)
	}
	platform := firstNonEmpty(input.Platform, input.Build.Platform)
	if platform != "" {
		args = append(args, "--platform", platform)
	}
	keys := sortedKeys(input.Build.Args)
	for _, key := range keys {
		args = append(args, "--build-arg", key+"="+input.Build.Args[key])
	}
	args = append(args, input.Build.Context)
	return e.run(ctx, binary, nil, args...)
}

func (e Executor) create(ctx context.Context, binary string, input ociProtocol.Request, secrets map[string]string) (ociProtocol.Response, error) {
	if input.Instance == nil || input.Instance.Name == "" || input.Instance.Image == "" {
		return ociProtocol.Response{}, errors.New("Container name and image are required")
	}
	spec := input.Instance
	args := []string{"create", "--name", spec.Name}
	if spec.ApplicationID != "" {
		args = append(args, "--label", "co.xallet.application="+spec.ApplicationID)
	}
	args = append(args, "--label", "co.xallet.managed=true")
	if input.ContainerID != "" {
		args = append(args, "--label", "co.xallet.container="+input.ContainerID)
	}
	if spec.ServiceID != "" {
		args = append(args, "--label", "co.xallet.service="+spec.ServiceID)
	}
	if spec.Platform != "" {
		args = append(args, "--platform", spec.Platform)
	}
	for _, key := range sortedKeys(spec.Environment) {
		args = append(args, "--env", key+"="+spec.Environment[key])
	}
	for _, key := range spec.SecretEnvironmentKeys {
		args = append(args, "--env", key)
	}
	for _, hostname := range sortedKeys(spec.ExtraHosts) {
		args = append(args, "--add-host", hostname+":"+spec.ExtraHosts[hostname])
	}
	for _, key := range sortedKeys(spec.Endpoints) {
		endpoint := spec.Endpoints[key]
		if endpoint.Published <= 0 {
			continue
		}
		value := strconv.Itoa(endpoint.Published) + ":" + strconv.Itoa(endpoint.Target)
		if endpoint.Visibility == "private" {
			value = "127.0.0.1:" + value
		}
		if endpoint.Protocol == "udp" {
			value += "/udp"
		}
		args = append(args, "--publish", value)
	}
	volumes := append([]ociProtocol.VolumeSpec(nil), spec.Volumes...)
	sort.Slice(volumes, func(i, j int) bool { return volumes[i].Target < volumes[j].Target })
	for _, volume := range volumes {
		value := volume.Source + ":" + volume.Target
		if volume.ReadOnly {
			value += ":ro"
		}
		args = append(args, "--volume", value)
	}
	if len(spec.Networks) > 0 {
		args = append(args, "--network", spec.Networks[0])
		for _, alias := range spec.NetworkAliases {
			args = append(args, "--network-alias", alias)
		}
	}
	if spec.Resources.CPUs != "" {
		args = append(args, "--cpus", spec.Resources.CPUs)
	}
	if spec.Resources.Memory != "" {
		args = append(args, "--memory", spec.Resources.Memory)
	}
	if spec.Resources.PIDsLimit > 0 {
		args = append(args, "--pids-limit", strconv.Itoa(spec.Resources.PIDsLimit))
	}
	if len(spec.Resources.GPUs) > 0 {
		args = append(args, "--gpus", strings.Join(spec.Resources.GPUs, ","))
	}
	for _, device := range spec.Devices {
		value := device.Source
		if device.Target != "" {
			value += ":" + device.Target
		}
		if device.Permissions != "" {
			value += ":" + device.Permissions
		}
		args = append(args, "--device", value)
	}
	if spec.Health != nil {
		args = append(args, "--health-cmd", strings.Join(spec.Health.Command, " "))
		if spec.Health.IntervalSeconds > 0 {
			args = append(args, "--health-interval", strconv.Itoa(spec.Health.IntervalSeconds)+"s")
		}
		if spec.Health.TimeoutSeconds > 0 {
			args = append(args, "--health-timeout", strconv.Itoa(spec.Health.TimeoutSeconds)+"s")
		}
		if spec.Health.Retries > 0 {
			args = append(args, "--health-retries", strconv.Itoa(spec.Health.Retries))
		}
		if spec.Health.StartPeriodSeconds > 0 {
			args = append(args, "--health-start-period", strconv.Itoa(spec.Health.StartPeriodSeconds)+"s")
		}
	}
	if spec.User != "" {
		args = append(args, "--user", spec.User)
	}
	if spec.WorkingDir != "" {
		args = append(args, "--workdir", spec.WorkingDir)
	}
	if spec.ReadOnly {
		args = append(args, "--read-only")
	}
	if spec.Init {
		args = append(args, "--init")
	}
	if spec.Privileged {
		args = append(args, "--privileged")
	}
	for _, value := range spec.CapAdd {
		args = append(args, "--cap-add", value)
	}
	for _, value := range spec.SecurityOpt {
		args = append(args, "--security-opt", value)
	}
	args = append(args, spec.RunArgs...)
	args = append(args, spec.Image)
	args = append(args, spec.Command...)

	secretEnvironment := map[string]string{}
	for _, key := range spec.SecretEnvironmentKeys {
		if value, ok := secrets[key]; ok {
			secretEnvironment[key] = value
		}
	}
	var output []byte
	var err error
	if len(secretEnvironment) > 0 {
		runner, ok := e.config.Runner.(EnvironmentCommandRunner)
		if !ok {
			return ociProtocol.Response{}, fmt.Errorf("%s command runner does not support secret environment injection", input.EngineID)
		}
		output, err = runner.RunEnvironment(ctx, secretEnvironment, binary, args...)
	} else {
		output, err = e.config.Runner.Run(ctx, binary, args...)
	}
	if err != nil {
		return ociProtocol.Response{}, err
	}
	return ociProtocol.Response{
		Protocol: input.Protocol, RequestID: input.RequestID, OK: true,
		Instance: &ociProtocol.EngineInstance{ID: createdNativeID(input.EngineID, output, spec.Name), EngineID: input.EngineID},
	}, nil
}

func (e Executor) start(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.InstanceID == "" {
		return errors.New("Container identity is required")
	}
	return e.run(ctx, binary, nil, "start", input.InstanceID)
}

func (e Executor) stop(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.InstanceID == "" {
		return errors.New("Container identity is required")
	}
	timeout := input.Tail
	if timeout <= 0 {
		timeout = 10
	}
	return e.run(ctx, binary, nil, "stop", "--time", strconv.Itoa(timeout), input.InstanceID)
}

func (e Executor) remove(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.InstanceID == "" {
		return errors.New("Container identity is required")
	}
	command := "rm"
	if input.EngineID == "apple-container" {
		command = "delete"
	}
	return e.run(ctx, binary, nil, command, input.InstanceID)
}

func (e Executor) logs(ctx context.Context, binary string, input ociProtocol.Request) (string, error) {
	if input.InstanceID == "" {
		return "", errors.New("Container identity is required")
	}
	tail := input.Tail
	if tail <= 0 {
		tail = 200
	}
	args := []string{"logs"}
	if input.EngineID == "apple-container" {
		args = append(args, "-n", strconv.Itoa(tail))
	} else {
		args = append(args, "--tail", strconv.Itoa(tail))
	}
	args = append(args, input.InstanceID)
	output, err := e.config.Runner.Run(ctx, binary, args...)
	return string(output), err
}

func (e Executor) inspect(ctx context.Context, binary string, input ociProtocol.Request) (ociProtocol.InstanceState, error) {
	if input.InstanceID == "" {
		return ociProtocol.InstanceState{}, errors.New("Container identity is required")
	}
	args := []string{"inspect", input.InstanceID}
	if input.EngineID == "docker" {
		args = []string{"inspect", "--format", "{{json .State}}", input.InstanceID}
	} else if input.EngineID == "podman" {
		args = []string{"inspect", "--format", "json", input.InstanceID}
	}
	output, err := e.config.Runner.Run(ctx, binary, args...)
	if err != nil {
		message := strings.ToLower(string(output))
		if strings.Contains(message, "no such") || strings.Contains(message, "not found") {
			return ociProtocol.InstanceState{Status: "missing"}, nil
		}
		return ociProtocol.InstanceState{}, err
	}
	compact := strings.NewReplacer(" ", "", "\n", "", "\r", "", "\t", "").Replace(strings.ToLower(string(output)))
	running := strings.Contains(compact, `"running":true`) || strings.Contains(compact, `"status":"running"`) || strings.Contains(compact, `"state":"running"`)
	status := "stopped"
	if running {
		status = "running"
	}
	health, healthy := "", false
	switch {
	case strings.Contains(compact, `"health":{"status":"healthy"`), strings.Contains(compact, `"healthcheck":{"status":"healthy"`):
		health, healthy = "healthy", true
	case strings.Contains(compact, `"health":{"status":"starting"`), strings.Contains(compact, `"healthcheck":{"status":"starting"`):
		health = "starting"
	case strings.Contains(compact, `"health":{"status":"unhealthy"`), strings.Contains(compact, `"healthcheck":{"status":"unhealthy"`):
		health = "unhealthy"
	}
	return ociProtocol.InstanceState{Exists: true, Running: running, Status: status, Healthy: healthy, Health: health}, nil
}

func (e Executor) ensureNetwork(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.EngineID == "apple-container" {
		return errors.New("custom network management is not supported")
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("network name is required")
	}
	if output, err := e.config.Runner.Run(ctx, binary, "network", "inspect", input.Name); err == nil {
		return nil
	} else if !notFoundOutput(output) {
		return err
	}
	args := []string{"network", "create", "--label", "co.xallet.managed=true"}
	if input.NetworkSpec != nil {
		if input.NetworkSpec.Driver != "" {
			args = append(args, "--driver", input.NetworkSpec.Driver)
		}
		if input.NetworkSpec.Internal {
			args = append(args, "--internal")
		}
		for _, key := range sortedKeys(input.NetworkSpec.Labels) {
			args = append(args, "--label", key+"="+input.NetworkSpec.Labels[key])
		}
	}
	args = append(args, input.Name)
	return e.run(ctx, binary, nil, args...)
}

func (e Executor) connectNetwork(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.EngineID == "apple-container" {
		return errors.New("custom network management is not supported")
	}
	if input.InstanceID == "" || input.Network == "" {
		return errors.New("Container identity and network are required")
	}
	args := []string{"network", "connect"}
	for _, alias := range input.Aliases {
		args = append(args, "--alias", alias)
	}
	args = append(args, input.Network, input.InstanceID)
	return e.run(ctx, binary, nil, args...)
}

func (e Executor) removeNetwork(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.EngineID == "apple-container" {
		return nil
	}
	if input.Name == "" {
		return errors.New("network name is required")
	}
	output, err := e.config.Runner.Run(ctx, binary, "network", "rm", input.Name)
	if err != nil && !notFoundOutput(output) {
		return err
	}
	return nil
}

func (e Executor) ensureVolume(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.EngineID == "apple-container" {
		return errors.New("custom volume management is not supported")
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("volume name is required")
	}
	if output, err := e.config.Runner.Run(ctx, binary, "volume", "inspect", input.Name); err == nil {
		return nil
	} else if !notFoundOutput(output) {
		return err
	}
	args := []string{"volume", "create", "--label", "co.xallet.managed=true"}
	for _, key := range sortedKeys(input.Labels) {
		args = append(args, "--label", key+"="+input.Labels[key])
	}
	args = append(args, input.Name)
	return e.run(ctx, binary, nil, args...)
}

func (e Executor) removeVolume(ctx context.Context, binary string, input ociProtocol.Request) error {
	if input.Name == "" {
		return errors.New("volume name is required")
	}
	output, err := e.config.Runner.Run(ctx, binary, "volume", "rm", input.Name)
	if err != nil && !notFoundOutput(output) {
		return err
	}
	return nil
}

func (e Executor) exec(ctx context.Context, binary string, input ociProtocol.Request) (string, error) {
	if input.InstanceID == "" || len(input.Args) == 0 {
		return "", errors.New("Container identity and exec command are required")
	}
	output, err := e.config.Runner.Run(ctx, binary, append([]string{"exec", input.InstanceID}, input.Args...)...)
	return string(output), err
}

func (e Executor) stats(ctx context.Context, binary string, input ociProtocol.Request) (map[string]string, error) {
	if input.EngineID == "apple-container" {
		return nil, errors.New("stats are not supported")
	}
	if input.InstanceID == "" {
		return nil, errors.New("Container identity is required")
	}
	output, err := e.config.Runner.Run(ctx, binary, "stats", "--no-stream", "--format", `{{json .}}`, input.InstanceID)
	if err != nil {
		return nil, err
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(output))), &values); err != nil {
		return nil, fmt.Errorf("decode Container stats: %w", err)
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = fmt.Sprint(value)
	}
	return result, nil
}

func (e Executor) events(ctx context.Context, binary string, input ociProtocol.Request) (string, error) {
	if input.EngineID == "apple-container" {
		return "", errors.New("events are not supported")
	}
	args := []string{"events", "--filter", "label=co.xallet.managed=true"}
	if input.Since != "" {
		args = append(args, "--since", input.Since)
	}
	if input.Until != "" {
		args = append(args, "--until", input.Until)
	}
	output, err := e.config.Runner.Run(ctx, binary, args...)
	return string(output), err
}

func (e Executor) pruneImages(ctx context.Context, binary string) (string, error) {
	output, err := e.config.Runner.Run(ctx, binary, "image", "prune", "--force", "--filter", "label=co.xallet.managed=true")
	return string(output), err
}

func (e Executor) pruneVolumes(ctx context.Context, binary string) (string, error) {
	if binary == "container" {
		return "", errors.New("volume pruning is not supported")
	}
	output, err := e.config.Runner.Run(ctx, binary, "volume", "prune", "--force", "--filter", "label=co.xallet.managed=true")
	return string(output), err
}

func (e Executor) login(ctx context.Context, binary string, input ociProtocol.Request, secrets map[string]string) error {
	if input.Registry == "" || input.Username == "" || input.PasswordEnvironmentKey == "" {
		return errors.New("registry, username, and password environment key are required")
	}
	password := secrets[input.PasswordEnvironmentKey]
	if password == "" {
		return errors.New("registry password is unavailable")
	}
	runner, ok := e.config.Runner.(InputCommandRunner)
	if !ok {
		return errors.New("command runner does not support password input")
	}
	_, err := runner.RunInput(ctx, []byte(password), binary, "login", "--username", input.Username, "--password-stdin", input.Registry)
	return err
}

func (e Executor) listContainers(ctx context.Context, binary, engineID string, managed bool) ([]string, error) {
	if engineID == "apple-container" {
		return nil, errors.New("container listing is not supported")
	}
	args := []string{"ps", "-a", "-q", "--no-trunc"}
	if managed {
		args = append(args, "--filter", "label=co.xallet.managed=true")
	}
	return e.list(ctx, binary, args...)
}

func (e Executor) listNetworks(ctx context.Context, binary, engineID string, managed bool) ([]string, error) {
	if engineID == "apple-container" {
		return nil, nil
	}
	args := []string{"network", "ls", "-q", "--no-trunc"}
	if managed {
		args = append(args, "--filter", "label=co.xallet.managed=true")
	}
	return e.list(ctx, binary, args...)
}

func (e Executor) listVolumes(ctx context.Context, binary, engineID string, managed bool) ([]string, error) {
	if engineID == "apple-container" {
		return nil, nil
	}
	args := []string{"volume", "ls", "-q"}
	if managed {
		args = append(args, "--filter", "label=co.xallet.managed=true")
	}
	return e.list(ctx, binary, args...)
}

func (e Executor) listPocketContainers(ctx context.Context, binary string, input ociProtocol.Request) ([]string, error) {
	if input.EngineID == "apple-container" {
		return nil, nil
	}
	if input.FilterApplicationID == "" {
		return nil, errors.New("application filter is required")
	}
	return e.list(ctx, binary, "ps", "-a", "-q", "--no-trunc", "--filter", "label=co.xallet.managed=true", "--filter", "label=co.xallet.application="+input.FilterApplicationID)
}

func (e Executor) list(ctx context.Context, binary string, args ...string) ([]string, error) {
	output, err := e.config.Runner.Run(ctx, binary, args...)
	if err != nil {
		return nil, err
	}
	items := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			items = append(items, line)
		}
	}
	return items, nil
}

func notFoundOutput(output []byte) bool {
	text := strings.ToLower(string(output))
	return strings.Contains(text, "not found") || strings.Contains(text, "no such")
}

func (e Executor) run(ctx context.Context, binary string, environment map[string]string, args ...string) error {
	output, err := e.config.Runner.Run(ctx, binary, args...)
	if err != nil {
		_ = output
		return err
	}
	return nil
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func createdNativeID(engineID string, output []byte, fallback string) string {
	if engineID != "docker" && engineID != "podman" {
		return fallback
	}
	value := strings.TrimSpace(string(output))
	if newline := strings.IndexByte(value, '\n'); newline >= 0 {
		value = strings.TrimSpace(value[:newline])
	}
	if len(value) < 12 {
		return fallback
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return fallback
		}
	}
	return value
}
