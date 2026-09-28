package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
)

// Called with reconcileMu held. Restore process selection and provider bindings;
// stopped Workers retain desired intent and resume through reconciliation.
func (s *Supervisor) restorePluginCompositionLocked(ctx context.Context, previous map[string]PluginManifest, originals map[string]Plugin, wasReady, touched map[string]bool) error {
	ids := make([]string, 0, len(touched))
	for id := range touched {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var failures []error
	for _, id := range ids {
		original := originals[id]
		current, found := s.plugins.Get(id)
		if found && reflect.ValueOf(current) != reflect.ValueOf(original) {
			if lifecycle, ok := current.(PluginLifecycle); ok {
				if err := lifecycle.Stop(ctx); err != nil {
					failures = append(failures, fmt.Errorf("rollback could not stop Package %s", id))
					continue // Do not start another process on an occupied endpoint.
				}
			}
			s.plugins.Remove(id)
		}
		if original != nil {
			s.plugins.Register(original)
			if lifecycle, ok := original.(PluginLifecycle); ok && wasReady[id] {
				if err := lifecycle.Start(ctx); err != nil {
					failures = append(failures, fmt.Errorf("rollback could not restart Package %s", id))
				}
			}
		}
	}
	if len(failures) == 0 {
		if err := s.configurePluginsLocked(ctx, s.root, pluginManifestMapValues(previous)); err != nil {
			failures = append(failures, fmt.Errorf("rollback could not restore Package bindings"))
		}
	}
	s.WakeReconciler()
	return errors.Join(failures...)
}
