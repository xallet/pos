package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

// Plugin is the process-backed provider boundary. Provider mechanics live
// outside xalletd's neutral runtime core.
type Plugin interface {
	ID() string
	Descriptor() pluginprotocol.Descriptor
	Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error)
	Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error)
}

type VirtualizerComponent = Plugin

type ProcessPlugin struct {
	id          string
	executable  string
	args        []string
	environment map[string]string
	root        string
}

func NewProcessPlugin(id, executable string, args []string, environment map[string]string, root string) *ProcessPlugin {
	return &ProcessPlugin{
		id:          strings.ToLower(strings.TrimSpace(id)),
		executable:  strings.TrimSpace(executable),
		args:        append([]string(nil), args...),
		environment: cloneStringMap(environment),
		root:        root,
	}
}

// ProcessVirtualizerComponent is retained as a compatibility name for the
// first virtualizer plugin category.
type ProcessVirtualizerComponent = ProcessPlugin

func NewProcessVirtualizerComponent(id, executable string, args []string, environment map[string]string, root string) *ProcessPlugin {
	return NewProcessPlugin(id, executable, args, environment, root)
}

func (c *ProcessPlugin) ID() string {
	if c == nil {
		return ""
	}
	return c.id
}

func (c *ProcessPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: c.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindVirtualizer},
		Capabilities: []string{
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
		},
	}
}

func (c *ProcessPlugin) Apply(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return c.call(ctx, load, driver, pluginprotocol.OperationApply)
}

func (c *ProcessPlugin) Deploy(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return c.Apply(ctx, load, driver)
}

func (c *ProcessPlugin) Remove(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return c.call(ctx, load, driver, pluginprotocol.OperationRemove)
}

func (c *ProcessPlugin) call(ctx context.Context, load Manifest, driver *Driver, operation string) (pluginprotocol.Result, error) {
	if c == nil || strings.TrimSpace(c.executable) == "" {
		return pluginprotocol.Result{}, fmt.Errorf("plugin %q executable is not configured", c.ID())
	}
	environment := mergedEnvironment(mergedEnvironmentOverrides(c.environment, driver.Environment))
	handshake := pluginprotocol.Request{
		Protocol:  pluginprotocol.Version,
		RequestID: load.ID + ":handshake",
		Operation: pluginprotocol.OperationHandshake,
		Plugin:    c.ID(),
		Provider:  driver.Provider,
		Kind:      pluginprotocol.KindVirtualizer,
	}
	handshakeResponse, err := c.invoke(ctx, handshake, environment)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	if handshakeResponse.Plugin == nil {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin handshake did not return a descriptor", c.id)
	}
	if !strings.EqualFold(handshakeResponse.Plugin.ID, c.ID()) {
		return pluginprotocol.Result{}, fmt.Errorf("plugin handshake identified %q, expected %q", handshakeResponse.Plugin.ID, c.ID())
	}
	requiredCapability := string(pluginprotocol.CapabilityApply)
	if operation == pluginprotocol.OperationRemove {
		requiredCapability = string(pluginprotocol.CapabilityRemove)
	}
	if !containsPluginCapability(handshakeResponse.Plugin.Capabilities, requiredCapability) {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin does not advertise %s capability", c.id, requiredCapability)
	}
	request := pluginprotocol.Request{
		Protocol:      pluginprotocol.Version,
		RequestID:     load.ID + ":" + operation,
		Operation:     operation,
		Plugin:        c.ID(),
		Provider:      driver.Provider,
		Kind:          pluginprotocol.KindVirtualizer,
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
	response, err := c.invoke(ctx, request, environment)
	if err != nil {
		return dereferenceResult(response.Result), err
	}
	if !response.OK {
		return dereferenceResult(response.Result), fmt.Errorf("%s plugin: %s", c.id, response.Error)
	}
	return dereferenceResult(response.Result), nil
}

func (c *ProcessPlugin) invoke(ctx context.Context, request pluginprotocol.Request, environment []string) (pluginprotocol.Response, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return pluginprotocol.Response{}, fmt.Errorf("encode plugin request: %w", err)
	}
	command := exec.CommandContext(ctx, c.executable, c.args...)
	command.Dir = c.root
	command.Env = environment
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
		return pluginprotocol.Response{}, fmt.Errorf("%s plugin: %s", c.id, message)
	}
	var response pluginprotocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		return pluginprotocol.Response{}, fmt.Errorf("decode %s plugin response: %w", c.id, err)
	}
	if response.Protocol != pluginprotocol.Version {
		return response, fmt.Errorf("%s plugin returned unsupported protocol %q", c.id, response.Protocol)
	}
	if !response.OK {
		return response, fmt.Errorf("%s plugin: %s", c.id, response.Error)
	}
	return response, nil
}

func containsPluginCapability(capabilities []string, required string) bool {
	for _, capability := range capabilities {
		if strings.EqualFold(strings.TrimSpace(capability), required) || strings.HasSuffix(strings.ToLower(strings.TrimSpace(capability)), "."+strings.ToLower(required)) {
			return true
		}
	}
	return false
}

func (c *ProcessPlugin) workDir(driver *Driver) string {
	directory := c.root
	if driver != nil && strings.TrimSpace(driver.CWD) != "" {
		directory = filepath.Join(c.root, driver.CWD)
	}
	return directory
}

func dereferenceResult(result *pluginprotocol.Result) pluginprotocol.Result {
	if result == nil {
		return pluginprotocol.Result{}
	}
	return *result
}
