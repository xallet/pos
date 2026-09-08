package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/akive/xallet/backend/protocol/plugin"
)

func (c *ProcessPlugin) Start(ctx context.Context) error {
	if c == nil {
		return errors.New("plugin is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.startMu.Lock()
	defer c.startMu.Unlock()
	c.lifecycleMu.Lock()
	if c.lifecycle.Status == PluginStatusReady && c.lifecycle.Ready {
		c.lifecycleMu.Unlock()
		return nil
	}
	c.lifecycle.Status = PluginStatusStarting
	c.lifecycle.Ready = false
	c.lifecycle.Health = "starting"
	c.lifecycle.LastError = ""
	c.lifecycleMu.Unlock()

	if err := c.startPersistentProcess(ctx); err != nil {
		c.recordPluginFailure(err)
		return err
	}
	kind := c.defaultPluginKind()
	_, err := c.handshakeDescriptor(ctx, c.ID()+":lifecycle", kind, c.ID(), "", "", mergedEnvironment(c.environment))
	if err != nil {
		c.recordPluginFailure(err)
		return err
	}
	now := lifecycleTimeNow()
	c.lifecycleMu.Lock()
	c.lifecycle.Status = PluginStatusReady
	c.lifecycle.Ready = true
	c.lifecycle.Health = "healthy"
	c.lifecycle.StartedAt = now
	c.lifecycle.ReadyAt = now
	c.lifecycle.LastHealthAt = now
	c.lifecycle.LastError = ""
	c.lifecycleMu.Unlock()
	c.invocationMu.Lock()
	c.draining = false
	c.invocationMu.Unlock()
	return nil
}

func (c *ProcessPlugin) Stop(ctx context.Context) error {
	if c == nil {
		return errors.New("plugin is not configured")
	}
	if err := lifecycleContextError(ctx); err != nil {
		return err
	}
	c.startMu.Lock()
	defer c.startMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	drainCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c.invocationMu.Lock()
	c.draining = true
	done := c.invocationsDone
	active := c.activeInvocations
	c.invocationMu.Unlock()
	if active > 0 {
		select {
		case <-done:
		case <-drainCtx.Done():
			c.invocationMu.Lock()
			c.draining = false
			c.invocationMu.Unlock()
			return fmt.Errorf("drain Package %s: %w", c.ID(), drainCtx.Err())
		}
	}
	if err := c.stopPersistentProcess(drainCtx); err != nil {
		c.recordPluginFailure(err)
		return err
	}
	now := lifecycleTimeNow()
	c.lifecycleMu.Lock()
	c.lifecycle.Status = PluginStatusStopped
	c.lifecycle.Ready = false
	c.lifecycle.Health = "stopped"
	c.lifecycle.StoppedAt = now
	c.lifecycle.LastError = ""
	c.lifecycleMu.Unlock()
	return nil
}

func (c *ProcessPlugin) beginInvocation() error {
	c.invocationMu.Lock()
	defer c.invocationMu.Unlock()
	if c.draining {
		return fmt.Errorf("%s plugin is draining", c.ID())
	}
	if c.activeInvocations == 0 {
		c.invocationsDone = make(chan struct{})
	}
	c.activeInvocations++
	return nil
}

func (c *ProcessPlugin) endInvocation() {
	c.invocationMu.Lock()
	defer c.invocationMu.Unlock()
	c.activeInvocations--
	if c.activeInvocations == 0 {
		close(c.invocationsDone)
	}
}

func (c *ProcessPlugin) Restart(ctx context.Context) error {
	if c == nil {
		return errors.New("plugin is not configured")
	}
	if err := c.Stop(ctx); err != nil {
		return err
	}
	c.lifecycleMu.Lock()
	c.lifecycle.RestartCount++
	c.lifecycleMu.Unlock()
	return c.Start(ctx)
}

func (c *ProcessPlugin) CheckHealth(ctx context.Context) (PluginLifecycleState, error) {
	if c == nil {
		return PluginLifecycleState{}, errors.New("plugin is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	state := c.LifecycleState()
	if state.Status == PluginStatusStopped {
		return state, errors.New("plugin is stopped")
	}
	if err := c.beginInvocation(); err != nil {
		return state, err
	}
	defer c.endInvocation()
	kind := c.defaultPluginKind()
	descriptor, err := c.handshakeDescriptor(ctx, c.ID()+":health", kind, c.ID(), "", "", mergedEnvironment(c.environment))
	if err != nil {
		c.recordPluginFailure(err)
		return c.LifecycleState(), err
	}
	if !containsPluginCapability(descriptor.Capabilities, pluginprotocol.OperationHealth) {
		c.markPluginReady("healthy")
		return c.LifecycleState(), nil
	}
	result, err := c.Invoke(ctx, PluginInvocation{Operation: pluginprotocol.OperationHealth, Kind: kind, PackageID: c.ID()})
	if err != nil {
		return c.LifecycleState(), err
	}
	health := strings.ToLower(strings.TrimSpace(result.Status))
	if health == "" {
		health = "healthy"
	}
	c.markPluginReady(health)
	return c.LifecycleState(), nil
}

func (c *ProcessPlugin) LifecycleState() PluginLifecycleState {
	if c == nil {
		return PluginLifecycleState{Status: PluginStatusFailed, Health: "unavailable"}
	}
	c.lifecycleMu.RLock()
	defer c.lifecycleMu.RUnlock()
	state := c.lifecycle
	state.ConfiguredAt = cloneLifecycleTime(state.ConfiguredAt)
	state.StartedAt = cloneLifecycleTime(state.StartedAt)
	state.ReadyAt = cloneLifecycleTime(state.ReadyAt)
	state.StoppedAt = cloneLifecycleTime(state.StoppedAt)
	state.LastHealthAt = cloneLifecycleTime(state.LastHealthAt)
	return state
}

func (c *ProcessPlugin) defaultPluginKind() pluginprotocol.Kind {
	for _, kind := range c.descriptor.Kinds {
		if kind != "" {
			return kind
		}
	}
	return pluginprotocol.KindPackage
}

func (c *ProcessPlugin) markPluginReady(health string) {
	now := lifecycleTimeNow()
	c.lifecycleMu.Lock()
	c.lifecycle.Status = PluginStatusReady
	c.lifecycle.Ready = true
	c.lifecycle.Health = health
	c.lifecycle.ReadyAt = now
	c.lifecycle.LastHealthAt = now
	c.lifecycle.LastError = ""
	c.lifecycleMu.Unlock()
}

func (c *ProcessPlugin) recordPluginFailure(err error) {
	now := lifecycleTimeNow()
	c.lifecycleMu.Lock()
	c.lifecycle.Status = PluginStatusFailed
	c.lifecycle.Ready = false
	c.lifecycle.Health = "failed"
	c.lifecycle.FailureCount++
	c.lifecycle.LastHealthAt = now
	c.lifecycle.LastError = safePluginFailure(err)
	c.lifecycleMu.Unlock()
}

func safePluginFailure(err error) string {
	if err == nil {
		return ""
	}
	// Lifecycle state is public operational metadata. Keep it bounded and
	// generic; detailed diagnostics remain in the local process log/result.
	return "plugin operation failed"
}

func lifecycleContextError(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}

func lifecycleTimeNow() *time.Time {
	now := time.Now().UTC()
	return &now
}

func cloneLifecycleTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (c *ProcessPlugin) handshakeDescriptor(ctx context.Context, requestID string, kind pluginprotocol.Kind, packageID, nodeID, provider string, environment []string) (pluginprotocol.Descriptor, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	handshake := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: requestID, Operation: pluginprotocol.OperationHandshake,
		Plugin: c.ID(), PackageID: packageID, NodeID: nodeID, Provider: provider, Kind: kind,
	}
	response, err := c.invoke(ctx, handshake, environment)
	if err != nil {
		return pluginprotocol.Descriptor{}, err
	}
	if response.Plugin == nil {
		return pluginprotocol.Descriptor{}, fmt.Errorf("%s plugin handshake did not return a descriptor", c.id)
	}
	descriptor := *response.Plugin
	if err := descriptor.Validate(); err != nil {
		return pluginprotocol.Descriptor{}, fmt.Errorf("%s plugin handshake descriptor: %w", c.id, err)
	}
	if !strings.EqualFold(descriptor.ID, c.ID()) {
		return pluginprotocol.Descriptor{}, fmt.Errorf("plugin handshake identified %q, expected %q", descriptor.ID, c.ID())
	}
	if strings.TrimSpace(descriptor.Version) != strings.TrimSpace(c.descriptor.Version) {
		return pluginprotocol.Descriptor{}, fmt.Errorf("%s plugin handshake version does not match the selected Package version", c.id)
	}
	if !containsPluginKind(descriptor.Kinds, kind) {
		return pluginprotocol.Descriptor{}, fmt.Errorf("%s plugin does not advertise %s kind", c.id, kind)
	}
	return descriptor, nil
}
