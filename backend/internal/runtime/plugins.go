package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

// PluginRegistry holds separately installed Xallet plugins. It is deliberately
// independent from the generic command-driver registry. Provider plugins can
// serve virtualizer, container, layer, manager, network, and storage intents;
// a package itself is an artifact managed by a manager, not a plugin kind.
type PluginRegistry struct {
	plugins map[string]Plugin
}

func NewPluginRegistry() *PluginRegistry {
	return &PluginRegistry{plugins: make(map[string]Plugin)}
}

func (r *PluginRegistry) Register(plugin Plugin) {
	if r == nil || plugin == nil || strings.TrimSpace(plugin.ID()) == "" {
		return
	}
	if r.plugins == nil {
		r.plugins = make(map[string]Plugin)
	}
	id := strings.ToLower(strings.TrimSpace(plugin.ID()))
	versionedID := id + "@" + strings.TrimSpace(plugin.Descriptor().Version)
	if existing, ok := r.plugins[id]; !ok || comparePluginVersions(plugin.Descriptor().Version, existing.Descriptor().Version) > 0 {
		r.plugins[id] = plugin
	}
	r.plugins[versionedID] = plugin
}

func (r *PluginRegistry) RegisterAlias(alias string, plugin Plugin) {
	if r == nil || plugin == nil || strings.TrimSpace(alias) == "" {
		return
	}
	if r.plugins == nil {
		r.plugins = make(map[string]Plugin)
	}
	r.plugins[strings.ToLower(strings.TrimSpace(alias))] = plugin
}

func (r *PluginRegistry) Get(id string) (Plugin, bool) {
	if r == nil {
		return nil, false
	}
	plugin, ok := r.plugins[strings.ToLower(strings.TrimSpace(id))]
	return plugin, ok
}

func (r *PluginRegistry) GetVersion(id, version string) (Plugin, bool) {
	if strings.TrimSpace(version) == "" {
		return r.Get(id)
	}
	return r.Get(strings.TrimSpace(id) + "@" + strings.TrimSpace(version))
}

func (s *Supervisor) SetPlugin(plugin Plugin) {
	if plugin == nil {
		return
	}
	s.reconcileMu.Lock()
	if s.plugins == nil {
		s.plugins = NewPluginRegistry()
	}
	s.plugins.Register(plugin)
	s.reconcileMu.Unlock()
}

// ConfigurePlugins registers executable artifacts selected by the registry.
// Downloading and verifying artifacts belongs to the registry installer; this
// method only connects installed artifacts to the runtime plugin registry.
func (s *Supervisor) ConfigurePlugins(ctx context.Context, root string, manifests []PluginManifest) error {
	for _, manifest := range manifests {
		if manifest.Protocol != pluginprotocol.Version {
			return fmt.Errorf("plugin %s uses unsupported protocol %q", manifest.ID, manifest.Protocol)
		}
		executable, installErr := installPlugin(ctx, root, manifest)
		if installErr != nil {
			return installErr
		}
		if strings.TrimSpace(executable) == "" {
			continue
		}
		plugin := NewProcessPlugin(manifest.ID, executable, nil, nil, root)
		s.SetPlugin(plugin)
		if strings.TrimSpace(manifest.Provider) != "" {
			s.reconcileMu.Lock()
			s.plugins.RegisterAlias(manifest.Provider, plugin)
			s.reconcileMu.Unlock()
		}
	}
	return nil
}

// SetVirtualizerComponent is retained as a source-compatible name while the
// first plugin category migrates from virtualizer adapters to plugins.
func (s *Supervisor) SetVirtualizerComponent(component VirtualizerComponent) {
	s.SetPlugin(component)
}
