package runtime

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type InstanceSpec struct {
	Name          string
	ApplicationID string
	ServiceID     string
	Image         string
	Platform      string
	Command       []string
	Environment   map[string]string
}

type EngineInstance struct {
	ID       string
	EngineID EngineID
}

type ContainerEngine interface {
	ID() EngineID
	Pull(context.Context, string, string) error
	Create(context.Context, InstanceSpec) (EngineInstance, error)
	Start(context.Context, EngineInstance) error
	Stop(context.Context, EngineInstance, int) error
	Remove(context.Context, EngineInstance) error
	Logs(context.Context, EngineInstance, int) (string, error)
}

type CLIContainerEngine struct {
	id     EngineID
	runner ProbeCommandRunner
}

func NewCLIContainerEngine(id EngineID, runner ProbeCommandRunner) *CLIContainerEngine {
	if runner == nil {
		runner = ExecProbeCommandRunner{}
	}
	return &CLIContainerEngine{id: id, runner: runner}
}

func (e *CLIContainerEngine) ID() EngineID { return e.id }

func (e *CLIContainerEngine) Pull(ctx context.Context, image, platform string) error {
	var name string
	var args []string
	switch e.id {
	case EngineDocker, EnginePodman:
		name = string(e.id)
		args = []string{"pull"}
		if platform != "" {
			args = append(args, "--platform", platform)
		}
		args = append(args, image)
	case EngineAppleContainer:
		name = "container"
		args = []string{"image", "pull", "--progress", "plain"}
		if platform != "" {
			args = append(args, "--platform", platform)
		}
		args = append(args, image)
	default:
		return fmt.Errorf("unsupported container engine %s", e.id)
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return engineCommandError(e.id, "pull", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Create(ctx context.Context, spec InstanceSpec) (EngineInstance, error) {
	name, args, err := e.createCommand(spec)
	if err != nil {
		return EngineInstance{}, err
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return EngineInstance{}, engineCommandError(e.id, "create", output, err)
	}
	return EngineInstance{ID: spec.Name, EngineID: e.id}, nil
}

func (e *CLIContainerEngine) Start(ctx context.Context, instance EngineInstance) error {
	name := e.binary()
	output, err := e.runner.Run(ctx, name, "start", instance.ID)
	if err != nil {
		return engineCommandError(e.id, "start", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Stop(ctx context.Context, instance EngineInstance, timeoutSeconds int) error {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 10
	}
	name := e.binary()
	args := []string{"stop"}
	switch e.id {
	case EngineDocker, EnginePodman:
		args = append(args, "--time", strconv.Itoa(timeoutSeconds), instance.ID)
	case EngineAppleContainer:
		args = append(args, "--time", strconv.Itoa(timeoutSeconds), instance.ID)
	default:
		return fmt.Errorf("unsupported container engine %s", e.id)
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return engineCommandError(e.id, "stop", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Remove(ctx context.Context, instance EngineInstance) error {
	name := e.binary()
	command := "rm"
	if e.id == EngineAppleContainer {
		command = "delete"
	}
	output, err := e.runner.Run(ctx, name, command, instance.ID)
	if err != nil {
		return engineCommandError(e.id, "remove", output, err)
	}
	return nil
}

func (e *CLIContainerEngine) Logs(ctx context.Context, instance EngineInstance, tail int) (string, error) {
	if tail <= 0 {
		tail = 200
	}
	name := e.binary()
	args := []string{"logs"}
	if e.id == EngineAppleContainer {
		args = append(args, "-n", strconv.Itoa(tail), instance.ID)
	} else {
		args = append(args, "--tail", strconv.Itoa(tail), instance.ID)
	}
	output, err := e.runner.Run(ctx, name, args...)
	if err != nil {
		return "", engineCommandError(e.id, "logs", output, err)
	}
	return string(output), nil
}

func (e *CLIContainerEngine) binary() string {
	if e.id == EngineAppleContainer {
		return "container"
	}
	return string(e.id)
}

func (e *CLIContainerEngine) createCommand(spec InstanceSpec) (string, []string, error) {
	if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Image) == "" {
		return "", nil, fmt.Errorf("container name and image are required")
	}
	name := e.binary()
	args := []string{"create", "--name", spec.Name}
	labels := []string{
		"co.xallet.application=" + spec.ApplicationID,
		"co.xallet.managed=true",
		"co.xallet.service=" + spec.ServiceID,
	}
	for _, label := range labels {
		args = append(args, "--label", label)
	}
	if spec.Platform != "" {
		args = append(args, "--platform", spec.Platform)
	}
	envKeys := make([]string, 0, len(spec.Environment))
	for key := range spec.Environment {
		envKeys = append(envKeys, key)
	}
	sort.Strings(envKeys)
	for _, key := range envKeys {
		args = append(args, "--env", key+"="+spec.Environment[key])
	}
	args = append(args, spec.Image)
	args = append(args, spec.Command...)
	return name, args, nil
}

func engineCommandError(id EngineID, action string, output []byte, err error) error {
	message := strings.TrimSpace(string(output))
	if message == "" {
		return fmt.Errorf("%s %s: %w", id, action, err)
	}
	return fmt.Errorf("%s %s: %s: %w", id, action, message, err)
}

type ContainerEngineRegistry struct {
	engines map[EngineID]ContainerEngine
}

func NewContainerEngineRegistry(engines ...ContainerEngine) *ContainerEngineRegistry {
	if len(engines) == 0 {
		engines = []ContainerEngine{
			NewCLIContainerEngine(EngineDocker, nil),
			NewCLIContainerEngine(EnginePodman, nil),
			NewCLIContainerEngine(EngineAppleContainer, nil),
		}
	}
	registry := &ContainerEngineRegistry{engines: make(map[EngineID]ContainerEngine, len(engines))}
	for _, engine := range engines {
		registry.engines[engine.ID()] = engine
	}
	return registry
}

func (r *ContainerEngineRegistry) Get(id EngineID) (ContainerEngine, bool) {
	engine, ok := r.engines[id]
	return engine, ok
}
