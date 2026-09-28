package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	"github.com/xallet/xallet/protocol/plugin"
	transportipc "github.com/xallet/xallet/transport/ipc"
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
	// RequestID lets Interface and other concurrent Package callers preserve
	// request correlation across the process boundary. Lifecycle callers may
	// leave it empty and receive the legacy deterministic fallback.
	RequestID string
	Kind      pluginprotocol.Kind
	Load      Manifest
	Driver    *Driver
	PocketID  string
	ItemID    string
	PackageID string
	// TargetPackageID identifies the Package being run or produced by the
	// selected implementation Package. PackageID remains the execution
	// boundary used for admission and transport identity.
	TargetPackageID   string
	NodeID            string
	WorkerID          string
	BuilderPackageID  string
	ContainerID       string
	ApprovalID        string
	CapabilityContext []string
	Authorization     *packageprotocol.AuthorizationContext
	HostDecisions     []hostprotocol.EnforcementDecision
	SecretRefs        []packageprotocol.SecretReference
	// SecretEnvironment is host-only configuration for one-shot Package
	// processes. Persistent Packages reject it: per-invocation values for those
	// Packages must use the dedicated one-time secret-delivery transport rather
	// than entering the normal plugin request or Intent payload.
	SecretEnvironment map[string]string
	Intent            json.RawMessage
	Checkpoint        *packageprotocol.WorkerCheckpoint
}

// PluginInvoker is implemented by plugins that support the complete
// lifecycle protocol. Plugin remains source-compatible for existing provider
// components that only implement apply/remove.
type PluginInvoker interface {
	Plugin
	Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error)
}

type PluginLifecycleStatus string

const (
	PluginStatusConfigured PluginLifecycleStatus = "configured"
	PluginStatusStarting   PluginLifecycleStatus = "starting"
	PluginStatusReady      PluginLifecycleStatus = "ready"
	PluginStatusStopped    PluginLifecycleStatus = "stopped"
	PluginStatusFailed     PluginLifecycleStatus = "failed"
)

// PluginLifecycleState is the kernel's safe operational projection of one
// Package host. It contains no command line, host path, provider response, or
// credential material.
type PluginLifecycleState struct {
	PluginID     string                `json:"pluginId"`
	Version      string                `json:"version"`
	Status       PluginLifecycleStatus `json:"status"`
	Ready        bool                  `json:"ready"`
	Health       string                `json:"health"`
	RestartCount int                   `json:"restartCount"`
	FailureCount int                   `json:"failureCount"`
	LastError    string                `json:"lastError,omitempty"`
	ConfiguredAt *time.Time            `json:"configuredAt,omitempty"`
	StartedAt    *time.Time            `json:"startedAt,omitempty"`
	ReadyAt      *time.Time            `json:"readyAt,omitempty"`
	StoppedAt    *time.Time            `json:"stoppedAt,omitempty"`
	LastHealthAt *time.Time            `json:"lastHealthAt,omitempty"`
}

// PluginLifecycle is implemented by process-backed Packages that can be
// started, stopped, restarted, and health-checked by the host.
type PluginLifecycle interface {
	Start(context.Context) error
	Stop(context.Context) error
	Restart(context.Context) error
	CheckHealth(context.Context) (PluginLifecycleState, error)
	LifecycleState() PluginLifecycleState
}

type VirtualizerComponent = Plugin

type ProcessPlugin struct {
	id                string
	executable        string
	args              []string
	environment       map[string]string
	root              string
	endpoint          string
	descriptor        pluginprotocol.Descriptor
	lifecycleMu       sync.RWMutex
	startMu           sync.Mutex
	invocationMu      sync.Mutex
	activeInvocations int
	draining          bool
	invocationsDone   chan struct{}
	processMu         sync.Mutex
	startAttempted    bool
	process           *exec.Cmd
	processDone       chan error
	lifecycle         PluginLifecycleState
}

func NewProcessPlugin(id, executable string, args []string, environment map[string]string, root string) *ProcessPlugin {
	return NewProcessPluginWithDescriptor(id, executable, args, environment, root, pluginprotocol.Descriptor{
		ID:       id,
		Version:  "0.1.0",
		Protocol: pluginprotocol.Version,
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindVirtualizer},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceObservation,
			pluginprotocol.SurfaceAction,
			pluginprotocol.SurfaceReconciliation,
		},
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
		lifecycle: PluginLifecycleState{
			PluginID: strings.TrimSpace(descriptor.ID), Version: strings.TrimSpace(descriptor.Version),
			Status: PluginStatusConfigured, Health: "unknown", ConfiguredAt: lifecycleTimeNow(),
		},
	}
}

// NewPersistentProcessPluginWithDescriptor creates a Package host that serves
// the plugin contract over a local IPC endpoint for its entire lifecycle.
// Stateful Packages use this boundary; one-shot Packages should continue to
// use NewProcessPluginWithDescriptor.
func NewPersistentProcessPluginWithDescriptor(id, executable string, args []string, environment map[string]string, root, endpoint string, descriptor pluginprotocol.Descriptor) *ProcessPlugin {
	plugin := NewProcessPluginWithDescriptor(id, executable, args, environment, root, descriptor)
	plugin.endpoint = strings.TrimSpace(endpoint)
	return plugin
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
	invocation, err := admitPackageInvocation(PluginInvocation{Operation: pluginprotocol.OperationApply, Kind: c.defaultPluginKind(), Load: load, Driver: driver}, c, packageRoleForKind(c.defaultPluginKind()))
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return c.Invoke(ctx, invocation)
}

func (c *ProcessPlugin) Deploy(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return c.Apply(ctx, load, driver)
}

func (c *ProcessPlugin) Remove(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	invocation, err := admitPackageInvocation(PluginInvocation{Operation: pluginprotocol.OperationRemove, Kind: c.defaultPluginKind(), Load: load, Driver: driver}, c, packageRoleForKind(c.defaultPluginKind()))
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return c.Invoke(ctx, invocation)
}

func (c *ProcessPlugin) Invoke(ctx context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	if c == nil || strings.TrimSpace(c.executable) == "" {
		return pluginprotocol.Result{}, fmt.Errorf("plugin %q executable is not configured", c.ID())
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if state := c.LifecycleState(); state.Status == PluginStatusStopped {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin is stopped", c.ID())
	}
	if err := c.beginInvocation(); err != nil {
		return pluginprotocol.Result{}, err
	}
	defer c.endInvocation()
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
		kind = c.defaultPluginKind()
	}
	// The process may describe fewer abilities than its registry definition,
	// but cannot expand the host-selected contract through its handshake.
	if !containsPluginKind(c.descriptor.Kinds, kind) {
		return pluginprotocol.Result{}, fmt.Errorf("%s selected Package does not declare %s kind", c.id, kind)
	}
	if !containsPluginCapability(c.descriptor.Capabilities, operation) {
		return pluginprotocol.Result{}, fmt.Errorf("%s selected Package does not declare %s capability", c.id, operation)
	}
	if surface := pluginprotocol.SurfaceForOperation(operation); surface != "" && len(c.descriptor.Surfaces) > 0 && !containsPluginSurface(c.descriptor.Surfaces, surface) {
		return pluginprotocol.Result{}, fmt.Errorf("%s selected Package does not declare %s surface", c.id, surface)
	}
	if err := packageprotocol.ValidateSecretReferences(invocation.SecretRefs); err != nil {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin secret references: %w", c.id, err)
	}
	for _, requested := range invocation.SecretRefs {
		if !containsSecretReference(c.descriptor.SecretRefs, requested) {
			return pluginprotocol.Result{}, fmt.Errorf("%s selected Package does not declare secret reference %q", c.id, requested.Name)
		}
	}
	requestID := strings.TrimSpace(invocation.RequestID)
	if requestID == "" {
		requestID = strings.TrimSpace(invocation.Load.ID)
	}
	if requestID == "" {
		requestID = strings.TrimSpace(invocation.PocketID)
	}
	if requestID == "" {
		requestID = c.ID()
	}
	environmentOverrides := mergedEnvironmentOverrides(c.environment, driver.Environment)
	environmentOverrides = mergedEnvironmentOverrides(environmentOverrides, invocation.SecretEnvironment)
	environment := mergedEnvironment(environmentOverrides)
	if c.persistent() && len(invocation.SecretEnvironment) > 0 {
		return pluginprotocol.Result{}, fmt.Errorf("persistent Package %s requires startup-scoped secret references", c.id)
	}
	handshakeDescriptor, err := c.handshakeDescriptor(ctx, requestID+":handshake", kind, firstNonEmpty(invocation.PackageID, c.ID()), invocation.NodeID, driver.Provider, environment)
	if err != nil {
		c.recordPluginFailure(err)
		return pluginprotocol.Result{}, err
	}
	requiredCapability := operation
	if !containsPluginCapability(handshakeDescriptor.Capabilities, requiredCapability) {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin does not advertise %s capability", c.id, requiredCapability)
	}
	if requiredSurface := pluginprotocol.SurfaceForOperation(operation); requiredSurface != "" && len(handshakeDescriptor.Surfaces) > 0 && !containsPluginSurface(handshakeDescriptor.Surfaces, requiredSurface) {
		return pluginprotocol.Result{}, fmt.Errorf("%s plugin does not advertise %s surface", c.id, requiredSurface)
	}
	for _, requested := range invocation.SecretRefs {
		if !containsSecretReference(handshakeDescriptor.SecretRefs, requested) {
			return pluginprotocol.Result{}, fmt.Errorf("%s plugin does not advertise secret reference %q", c.id, requested.Name)
		}
	}
	request := pluginprotocol.Request{
		Protocol:          pluginprotocol.Version,
		RequestID:         requestID + ":" + operation,
		Operation:         operation,
		Surface:           pluginprotocol.SurfaceForOperation(operation),
		Plugin:            c.ID(),
		PackageID:         firstNonEmpty(invocation.PackageID, c.ID()),
		TargetPackageID:   firstNonEmpty(invocation.TargetPackageID, driver.TargetPackage),
		NodeID:            invocation.NodeID,
		WorkerID:          invocation.WorkerID,
		BuilderPackageID:  invocation.BuilderPackageID,
		ContainerID:       invocation.ContainerID,
		ApprovalID:        invocation.ApprovalID,
		CapabilityContext: append([]string(nil), invocation.CapabilityContext...),
		Authorization:     cloneAuthorizationContext(invocation.Authorization),
		HostDecisions:     cloneHostDecisions(invocation.HostDecisions),
		SecretRefs:        append([]packageprotocol.SecretReference(nil), invocation.SecretRefs...),
		Provider:          driver.Provider,
		Kind:              kind,
		Component:         driver.Component,
		PocketID:          invocation.PocketID,
		ItemID:            firstNonEmpty(invocation.ItemID, invocation.Load.ItemID),
		LoadID:            invocation.Load.ID,
		ServiceID:         invocation.Load.ServiceID,
		Project:           driver.Project,
		WorkDir:           c.workDir(driver),
		Command:           driver.Command,
		Args:              driver.Args,
		RemoveCommand:     driver.RemoveCommand,
		RemoveArgs:        driver.RemoveArgs,
		Intent:            append(json.RawMessage(nil), invocation.Intent...),
		Checkpoint:        packageprotocol.CloneWorkerCheckpoint(invocation.Checkpoint),
	}
	if deadline, ok := ctx.Deadline(); ok {
		request.Deadline = deadline
	}
	response, err := c.invoke(ctx, request, environment)
	if err != nil {
		// Observation is best-effort by design: an unavailable provider or
		// engine must not make the Package itself unavailable for the next
		// action. Health and lifecycle operations remain authoritative for
		// Package health.
		if operation != pluginprotocol.OperationObserve {
			c.recordPluginFailure(err)
		}
		return dereferenceResult(response.Result), err
	}
	if !response.OK {
		err := fmt.Errorf("%s plugin: %s", c.id, response.Error)
		if operation != pluginprotocol.OperationObserve {
			c.recordPluginFailure(err)
		}
		return dereferenceResult(response.Result), err
	}
	c.markPluginReady(resultHealthStatus(operation, response.Result))
	return dereferenceResult(response.Result), nil
}

func cloneHostDecisions(values []hostprotocol.EnforcementDecision) []hostprotocol.EnforcementDecision {
	if len(values) == 0 {
		return nil
	}
	cloned := append([]hostprotocol.EnforcementDecision(nil), values...)
	for index := range cloned {
		if cloned[index].Permit != nil {
			permit := *cloned[index].Permit
			cloned[index].Permit = &permit
		}
	}
	return cloned
}

func cloneAuthorizationContext(value *packageprotocol.AuthorizationContext) *packageprotocol.AuthorizationContext {
	if value == nil {
		return nil
	}
	clone := *value
	clone.CapabilityContext = append([]string(nil), value.CapabilityContext...)
	return &clone
}

func resultHealthStatus(operation string, result *pluginprotocol.Result) string {
	if operation != pluginprotocol.OperationHealth || result == nil || strings.TrimSpace(result.Status) == "" {
		return "healthy"
	}
	return strings.ToLower(strings.TrimSpace(result.Status))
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
	descriptor.Surfaces = append([]pluginprotocol.Surface(nil), descriptor.Surfaces...)
	descriptor.Capabilities = append([]string(nil), descriptor.Capabilities...)
	descriptor.Provides = append([]string(nil), descriptor.Provides...)
	descriptor.Requires = append([]pluginprotocol.Requirement(nil), descriptor.Requires...)
	descriptor.Relationships = append([]packageprotocol.PackageRelationship(nil), descriptor.Relationships...)
	descriptor.SecretRefs = append([]packageprotocol.SecretReference(nil), descriptor.SecretRefs...)
	descriptor.Permissions = append([]string(nil), descriptor.Permissions...)
	descriptor.Platforms = append([]string(nil), descriptor.Platforms...)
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
	if c.persistent() {
		return c.invokePersistent(ctx, request)
	}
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
	if err := pluginprotocol.ValidateResponse(request, response); err != nil {
		return response, fmt.Errorf("%s plugin response: %w", c.id, err)
	}
	if !response.OK {
		return response, fmt.Errorf("%s plugin: %s", c.id, response.Error)
	}
	return response, nil
}

func (c *ProcessPlugin) persistent() bool {
	return c != nil && strings.TrimSpace(c.endpoint) != ""
}

func (c *ProcessPlugin) invokePersistent(ctx context.Context, request pluginprotocol.Request) (pluginprotocol.Response, error) {
	c.processMu.Lock()
	attempted, process, done := c.startAttempted, c.process, c.processDone
	c.processMu.Unlock()
	if attempted {
		if process == nil || done == nil {
			return pluginprotocol.Response{}, fmt.Errorf("%s Package has no admitted process", c.id)
		}
		select {
		case <-done:
			return pluginprotocol.Response{}, fmt.Errorf("%s Package process has exited", c.id)
		default:
		}
	}
	response, err := transportipc.PluginCall(ctx, c.endpoint, request)
	if err != nil {
		return response, err
	}
	if !response.OK {
		return response, fmt.Errorf("%s plugin: %s", c.id, response.Error)
	}
	return response, nil
}

func (c *ProcessPlugin) startPersistentProcess(ctx context.Context) error {
	if !c.persistent() {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.processMu.Lock()
	c.startAttempted = true
	if c.process != nil {
		c.processMu.Unlock()
		return c.waitPersistentEndpoint(ctx)
	}
	if err := preparePackageEndpoint(ctx, c.endpoint); err != nil {
		c.processMu.Unlock()
		return fmt.Errorf("prepare %s Package IPC endpoint: %w", c.id, err)
	}
	command := exec.Command(c.executable, c.args...)
	command.Dir = c.root
	command.Env = mergedEnvironment(mergedEnvironmentOverrides(c.environment, map[string]string{
		"XALLET_PACKAGE_IPC_ENDPOINT": c.endpoint,
	}))
	command.Stdin = nil
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err := command.Start(); err != nil {
		c.processMu.Unlock()
		return fmt.Errorf("start %s Package: %w", c.id, err)
	}
	done := make(chan error, 1)
	c.process = command
	c.processDone = done
	c.processMu.Unlock()
	go func() {
		done <- command.Wait()
		// Readiness may consume the exit result before Stop observes it. Keep
		// completion observable to every later waiter after the result is read.
		close(done)
	}()
	return c.waitPersistentEndpoint(ctx)
}

func (c *ProcessPlugin) waitPersistentEndpoint(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	waitContext := ctx
	cancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		waitContext, cancel = context.WithTimeout(ctx, 5*time.Second)
	}
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		client, err := transportipc.DialPlugin(waitContext, c.endpoint)
		if err == nil {
			_ = client.Close()
			return nil
		}
		c.processMu.Lock()
		done := c.processDone
		c.processMu.Unlock()
		if done != nil {
			select {
			case processErr := <-done:
				if processErr == nil {
					return fmt.Errorf("%s Package exited before opening IPC", c.id)
				}
				return fmt.Errorf("%s Package exited before opening IPC: %w", c.id, processErr)
			default:
			}
		}
		select {
		case <-waitContext.Done():
			return fmt.Errorf("wait for %s Package IPC endpoint: %w", c.id, waitContext.Err())
		case <-ticker.C:
		}
	}
}

func (c *ProcessPlugin) stopPersistentProcess(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.processMu.Lock()
	command, done := c.process, c.processDone
	c.processMu.Unlock()
	if command == nil || command.Process == nil || done == nil {
		return nil
	}
	if err := command.Process.Signal(os.Interrupt); err != nil {
		_ = command.Process.Kill()
	}
	select {
	case <-done:
		c.clearPersistentProcess(command)
		return nil
	case <-ctx.Done():
		_ = command.Process.Kill()
		<-done
		c.clearPersistentProcess(command)
		return ctx.Err()
	}
}

func (c *ProcessPlugin) clearPersistentProcess(command *exec.Cmd) {
	c.processMu.Lock()
	if c.process == command {
		c.process = nil
		c.processDone = nil
	}
	c.processMu.Unlock()
}

func containsPluginCapability(capabilities []string, required string) bool {
	for _, capability := range capabilities {
		if strings.EqualFold(strings.TrimSpace(capability), required) || strings.HasSuffix(strings.ToLower(strings.TrimSpace(capability)), "."+strings.ToLower(required)) {
			return true
		}
	}
	return false
}

func containsPluginSurface(surfaces []pluginprotocol.Surface, required pluginprotocol.Surface) bool {
	for _, surface := range surfaces {
		if strings.EqualFold(strings.TrimSpace(string(surface)), strings.TrimSpace(string(required))) {
			return true
		}
	}
	return false
}

func containsSecretReference(references []packageprotocol.SecretReference, wanted packageprotocol.SecretReference) bool {
	for _, reference := range references {
		if reference.Name == wanted.Name && reference.Capability == wanted.Capability && reference.Required == wanted.Required {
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
