package runtime

import (
	"sort"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Composition projects runtime composition state into the public HTTP
// interface model. The HTTP Package owns the route and envelope; runtime owns
// only this adapter from internal manifest state.
func (f serverInterfaceFacade) V1Composition() httpinterface.V1CompositionView {
	s := f.server
	activeEntries := s.activePluginManifests()
	active := make([]httpinterface.V1CompositionPackage, 0, len(activeEntries))
	for _, manifest := range activeEntries {
		kinds := make([]string, 0, len(manifest.Kinds))
		for _, kind := range manifest.Kinds {
			kinds = append(kinds, string(kind))
		}
		surfaces := make([]string, 0, len(manifest.Surfaces))
		for _, surface := range manifest.Surfaces {
			surfaces = append(surfaces, string(surface))
		}
		active = append(active, httpinterface.V1CompositionPackage{
			ID: manifest.ID, Name: manifest.Name, Version: manifest.Version,
			Trust: string(manifest.EffectiveTrust()), Roles: packageRoleStrings(manifest.EffectiveRoles()),
			Kinds: kinds, Surfaces: surfaces, Capabilities: append([]string(nil), manifest.Capabilities...),
			Provides: append([]string(nil), manifest.Provides...),
		})
	}
	sort.Slice(active, func(i, j int) bool { return active[i].ID < active[j].ID })
	composition := s.RuntimeComposition()
	return httpinterface.V1CompositionView{
		APIVersion: composition.APIVersion, Kind: composition.Kind, ID: composition.ID,
		Configured: composition.Configured, Packages: v1CompositionPackageReferences(composition.Packages),
		RequiredCapabilities: append([]string(nil), composition.RequiredCapabilities...), ActivePackages: active,
	}
}

func v1CompositionPackageReferences(values []CompositionPackageReference) []httpinterface.V1CompositionPackageReference {
	result := make([]httpinterface.V1CompositionPackageReference, 0, len(values))
	for _, value := range values {
		result = append(result, httpinterface.V1CompositionPackageReference{ID: value.ID, Version: value.Version, Optional: value.Optional})
	}
	return result
}
