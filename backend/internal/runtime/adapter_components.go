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

// PluginInvocation carries a provider-neutral lifecycle request. It extends
// the original apply/remove boundary so organizers can use the same plugin
// transport for validate, plan, observe, update, and health operations.
type PluginInvocation struct {
	Operation string
	Kind      pluginprotocol.Kind
	Load      Manifest
	Driver    *Driver
	PocketID  string
	ItemID    string
	Intent    json.RawMessage
}

// PluginInvoker is implemented by plugins that support the complete
// lifecycle protocol. Plugin remains source-compatible for existing provider
// components that only implement apply/remove.
type PluginInvoker interface {
	Plugin
	Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error)
}

type VirtualizerComponent = Plugin

type ProcessPlugin struct {
	id          string
	executable  string
	args        []string
	environment map[string]string
	root        string
	descriptor  pluginprotocol.Descriptor
}

func NewProcessPlugin(id, executable string, args []string, environment map[string]string, root string) *ProcessPlugin {
	return NewProcessPluginWithDescriptor(id, executable, args, environment, root, pluginprotocol.Descriptor{
		ID:       id,
		Version:  "0.1.0",
		Protocol: pluginprotocol.Version,
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindVirtualizer},
		Capabilities: []string{
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
		},
	})
}

func NewProcessPluginWithDescriptor(id, executable string, args []string, environment map[string]string, root string, descriptor pluginprotocol.Descriptor) *ProcessPlugin {
	id = strings.ToLower(strings.TrimSpace(id))
	if strings.TrimSpace(descriptor.ID) == "" {
		descriptor.ID = id
	}
	if strings.TrimSpace(descriptor.Version) == "" {
		descriptor.Version = "0.1.0"
	}
	descriptor.Protocol = pluginprotocol.Version
	return &ProcessPlugin{
		id:          id,
		executable:  strings.TrimSpace(executable),
		args:        append([]string(nil), args...),
		environment: cloneStringMap(environment),
		root:        root,
		descriptor:  clonePluginDescriptor(descriptor),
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
	if c == nil {
		return pluginprotocol.Descriptor{}
	}
	return clonePluginDescriptor(c.descriptor)
}

func (c *ProcessPlugin) Apply(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return c.Invoke(ctx, PluginInvocation{Operation: pluginprotocol.OperationApply, Kind: pluginprotocol.KindVirtualizer, Load: load, Driver: driver})
}

func (c *ProcessPlugin) Deploy(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return c.Apply(ctx, load, driver)
}

func (c *ProcessPlugin) Remove(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return c.Invoke(ctx, PluginInvocation{Operation: pluginprotocol.OperationRemove, Kind: pluginprotocol.KindVirtualizer, Load: load, Driver: driver})
}

func (c *ProcessPlugin) Invoke(ctx context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	if c == nil || strings.TrimSpace(c.executable) == "" {
		return pluginprotocol.Result{}, fmt.Errorf("plugin %q executable is not configured", c.ID())
	}
	driver := invocation.Driver
	if driver == nil {
		driver = &Driver{}
	}
	operation := strings.TrimSpace(invocation.Operation)
	if operation == "" {
		operation = pluginprotocol.OperationApply
	}
	kind := invocation.Kind
	if kind == "" {
		kind = pluginprotocol.KindVirtualizer
	}
	requestID := strings.TrimSpace(invocation.Load.ID)
	if requestID == "" {
		requestID = strings.TrimSpace(invocation.PocketID)
	}
	if requestID == "" {
		requestID = c.ID()
	}
	environment := mergedEnvironment(mergedEnvironmentOverrides(c.environment, driver.Environment))
	handshake := pluginprotocol.Request{
		Protocol:  pluginprotocol.Version,
		RequestID: requestID + ":handshake",
		Operation: pluginprotocol.OperationHandshake,
		Plugin:    c.ID(),
		Provider:  driver.Provider,
		Kind:      kind,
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
	if !containsPluginKind(handshakeResponse.Plugin.Kinds, kind) {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin does not advertise %s kind", c.id, kind)
	}
	requiredCapability := operation
	if !containsPluginCapability(handshakeResponse.Plugin.Capabilities, requiredCapability) {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin does not advertise %s capability", c.id, requiredCapability)
	}
	request := pluginprotocol.Request{
		Protocol:      pluginprotocol.Version,
		RequestID:     requestID + ":" + operation,
		Operation:     operation,
		Plugin:        c.ID(),
		Provider:      driver.Provider,
		Kind:          kind,
		Component:     driver.Component,
		PocketID:      invocation.PocketID,
		ItemID:        firstNonEmpty(invocation.ItemID, invocation.Load.ItemID),
		LoadID:        invocation.Load.ID,
		ServiceID:     invocation.Load.ServiceID,
		Project:       driver.Project,
		WorkDir:       c.workDir(driver),
		Command:       driver.Command,
		Args:          driver.Args,
		RemoveCommand: driver.RemoveCommand,
		RemoveArgs:    driver.RemoveArgs,
		Intent:        append(json.RawMessage(nil), invocation.Intent...),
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

func containsPluginKind(kinds []pluginprotocol.Kind, required pluginprotocol.Kind) bool {
	for _, kind := range kinds {
		if strings.EqualFold(strings.TrimSpace(string(kind)), strings.TrimSpace(string(required))) {
			return true
		}
	}
	return false
}

func clonePluginDescriptor(descriptor pluginprotocol.Descriptor) pluginprotocol.Descriptor {
	descriptor.Kinds = append([]pluginprotocol.Kind(nil), descriptor.Kinds...)
	descriptor.Capabilities = append([]string(nil), descriptor.Capabilities...)
	return descriptor
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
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
