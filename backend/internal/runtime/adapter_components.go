package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/akive/xallet/backend/internal/adapterprotocol"
)

// VirtualizerComponent is the process-backed provider boundary. Provider
// mechanics live here, outside xalletd's neutral runtime core.
type VirtualizerComponent interface {
	ID() string
	Deploy(context.Context, Manifest, *Driver) (adapterprotocol.Result, error)
	Remove(context.Context, Manifest, *Driver) (adapterprotocol.Result, error)
}

type ProcessVirtualizerComponent struct {
	id          string
	executable  string
	args        []string
	environment map[string]string
	root        string
}

func NewProcessVirtualizerComponent(id, executable string, args []string, environment map[string]string, root string) *ProcessVirtualizerComponent {
	return &ProcessVirtualizerComponent{
		id:          strings.ToLower(strings.TrimSpace(id)),
		executable:  strings.TrimSpace(executable),
		args:        append([]string(nil), args...),
		environment: cloneStringMap(environment),
		root:        root,
	}
}

func (c *ProcessVirtualizerComponent) ID() string {
	if c == nil {
		return ""
	}
	return c.id
}

func (c *ProcessVirtualizerComponent) Deploy(ctx context.Context, load Manifest, driver *Driver) (adapterprotocol.Result, error) {
	return c.call(ctx, load, driver, adapterprotocol.OperationDeploy)
}

func (c *ProcessVirtualizerComponent) Remove(ctx context.Context, load Manifest, driver *Driver) (adapterprotocol.Result, error) {
	return c.call(ctx, load, driver, adapterprotocol.OperationRemove)
}

func (c *ProcessVirtualizerComponent) call(ctx context.Context, load Manifest, driver *Driver, operation string) (adapterprotocol.Result, error) {
	if c == nil || strings.TrimSpace(c.executable) == "" {
		return adapterprotocol.Result{}, fmt.Errorf("virtualizer component %q executable is not configured", c.ID())
	}
	request := adapterprotocol.Request{
		Protocol:      adapterprotocol.Version,
		RequestID:     load.ID + ":" + operation,
		Operation:     operation,
		Provider:      driver.Provider,
		Component:     driver.Component,
		LoadID:        load.ID,
		ServiceID:     load.ServiceID,
		Project:       driver.Project,
		WorkDir:       c.workDir(driver),
		Command:       driver.Command,
		Args:          driver.Args,
		RemoveCommand: driver.RemoveCommand,
		RemoveArgs:    driver.RemoveArgs,
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return adapterprotocol.Result{}, fmt.Errorf("encode adapter request: %w", err)
	}

	command := exec.CommandContext(ctx, c.executable, c.args...)
	command.Dir = c.root
	command.Env = mergedEnvironment(mergedEnvironmentOverrides(c.environment, driver.Environment))
	command.Stdin = bytes.NewReader(append(payload, '\n'))
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return adapterprotocol.Result{Status: "failed", Output: strings.TrimSpace(stdout.String())}, fmt.Errorf("%s adapter: %s", c.id, message)
	}
	var response adapterprotocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		return adapterprotocol.Result{}, fmt.Errorf("decode %s adapter response: %w", c.id, err)
	}
	if response.Protocol != adapterprotocol.Version {
		return adapterprotocol.Result{}, fmt.Errorf("%s adapter returned unsupported protocol %q", c.id, response.Protocol)
	}
	if !response.OK {
		return dereferenceResult(response.Result), fmt.Errorf("%s adapter: %s", c.id, response.Error)
	}
	return dereferenceResult(response.Result), nil
}

func (c *ProcessVirtualizerComponent) workDir(driver *Driver) string {
	directory := c.root
	if driver != nil && strings.TrimSpace(driver.CWD) != "" {
		directory = filepath.Join(c.root, driver.CWD)
	}
	return directory
}

func dereferenceResult(result *adapterprotocol.Result) adapterprotocol.Result {
	if result == nil {
		return adapterprotocol.Result{}
	}
	return *result
}

func (r *VirtualizerAdapterRegistry) RegisterComponent(component VirtualizerComponent) {
	if r == nil || component == nil || strings.TrimSpace(component.ID()) == "" {
		return
	}
	if r.components == nil {
		r.components = make(map[string]VirtualizerComponent)
	}
	r.components[strings.ToLower(strings.TrimSpace(component.ID()))] = component
}

func (r *VirtualizerAdapterRegistry) Component(id string) (VirtualizerComponent, bool) {
	if r == nil {
		return nil, false
	}
	component, ok := r.components[strings.ToLower(strings.TrimSpace(id))]
	return component, ok
}

func (s *Supervisor) SetVirtualizerComponent(component VirtualizerComponent) {
	if component == nil {
		return
	}
	s.reconcileMu.Lock()
	if s.virtualizers == nil {
		s.virtualizers = NewVirtualizerAdapterRegistry()
	}
	s.virtualizers.RegisterComponent(component)
	s.reconcileMu.Unlock()
}

func (s *Supervisor) registerConfiguredVirtualizerComponents() {
	configured := []struct {
		provider string
		env      string
	}{
		{provider: "cloudflare", env: "XALLET_ADAPTER_CLOUDFLARE"},
		{provider: "vercel", env: "XALLET_ADAPTER_VERCEL"},
	}
	for _, item := range configured {
		executable := strings.TrimSpace(os.Getenv(item.env))
		if executable == "" {
			continue
		}
		s.virtualizers.RegisterComponent(NewProcessVirtualizerComponent(item.provider, executable, nil, nil, s.root))
	}
}
