package runtime

import (
	"context"
	"fmt"
	"sort"
	"strings"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
)

// packageManagerInstallCapability is the scoped capability a Manager Package
// may publish when it owns one native package manager. The unscoped
// package.install.action capability remains the general development/default
// route.
func packageManagerInstallCapability(manager string) string {
	return installerprotocol.ScopedInstallActionCapability(packageManagerRouteKey(manager))
}

func packageManagerRouteKey(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "package:manager/")
	switch value {
	case "brew":
		return "homebrew"
	case "apt-get":
		return "apt"
	case "choco":
		return "chocolatey"
	case "port":
		return "macports"
	case "pip3":
		return "pip"
	default:
		return value
	}
}

func configuredPackageManagerRouteKeys(manifests []PluginManifest) []string {
	seen := map[string]bool{}
	for _, manifest := range manifests {
		for _, capability := range manifest.Provides {
			value := strings.ToLower(strings.TrimSpace(capability))
			if !strings.HasPrefix(value, installerprotocol.ScopedInstallActionCapabilityPrefix) {
				continue
			}
			manager := packageManagerRouteKey(strings.TrimPrefix(value, installerprotocol.ScopedInstallActionCapabilityPrefix))
			if manager != "" {
				seen[manager] = true
			}
		}
	}
	routes := make([]string, 0, len(seen))
	for manager := range seen {
		routes = append(routes, manager)
	}
	sort.Strings(routes)
	return routes
}

// packageManagerRouter lets independently composed Manager Packages own
// different native package managers. It is a runtime adapter only: all
// provider intent still crosses the typed installer Package protocol.
type packageManagerRouter struct {
	fallback PackageAdapter
	routes   map[string]PackageAdapter
}

func (r *packageManagerRouter) adapter(manager string) PackageAdapter {
	if r != nil {
		if adapter, ok := r.routes[packageManagerRouteKey(manager)]; ok && adapter != nil {
			return adapter
		}
		if r.fallback != nil {
			return r.fallback
		}
	}
	return UnavailablePackageAdapter{}
}

func (r *packageManagerRouter) Verify(ctx context.Context, managerID, packageName, binary string) (bool, error) {
	manager := packageManagerRouteKey(managerID)
	return r.adapter(manager).Verify(ctx, manager, packageName, binary)
}

func (r *packageManagerRouter) Install(ctx context.Context, managerID string, pkg PocketPackage) error {
	manager := packageManagerRouteKey(managerID)
	return r.adapter(manager).Install(ctx, manager, pkg)
}

// BuilderRecipes merges catalogues from all selected Manager Packages. A
// scoped Manager can therefore contribute recipes without requiring the
// generic Installer Manager to be present.
func (r *packageManagerRouter) BuilderRecipes(ctx context.Context, capability string) ([]installerprotocol.BuilderRecipe, error) {
	if r == nil {
		return nil, fmt.Errorf("installer Manager router is unavailable")
	}
	providers := make([]BuilderRecipeProvider, 0, len(r.routes)+1)
	if provider, ok := r.fallback.(BuilderRecipeProvider); ok {
		providers = append(providers, provider)
	}
	keys := make([]string, 0, len(r.routes))
	for key := range r.routes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if provider, ok := r.routes[key].(BuilderRecipeProvider); ok {
			providers = append(providers, provider)
		}
	}
	var firstErr error
	recipes := []installerprotocol.BuilderRecipe{}
	seen := map[string]bool{}
	for _, provider := range providers {
		values, err := provider.BuilderRecipes(ctx, capability)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, recipe := range values {
			key := recipe.Capability + "\x00" + recipe.Manager + "\x00" + recipe.Package + "\x00" + recipe.Binary
			if !seen[key] {
				seen[key] = true
				recipes = append(recipes, recipe)
			}
		}
	}
	if len(recipes) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return recipes, nil
}
