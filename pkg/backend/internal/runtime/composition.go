package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"sort"
	"strings"

	extension "github.com/xallet/xallet/protocol/extension"
	"gopkg.in/yaml.v3"
)

// PackageRequirement is a provider-neutral dependency declared by a Package.
// A requirement may name a Package, require a capability, or require a role.
// Resolution is performed by the kernel before a Package is activated.
type PackageRequirement struct {
	PackageID  string      `json:"packageId,omitempty" yaml:"packageId,omitempty"`
	Version    string      `json:"version,omitempty" yaml:"version,omitempty"`
	Capability string      `json:"capability,omitempty" yaml:"capability,omitempty"`
	Role       PackageRole `json:"role,omitempty" yaml:"role,omitempty"`
}

// CompositionPackageReference selects an installable Package for a runtime
// composition. Optional references may be absent on a particular Computer;
// required references make composition activation fail with a diagnostic.
type CompositionPackageReference struct {
	ID       string `json:"id" yaml:"id"`
	Version  string `json:"version,omitempty" yaml:"version,omitempty"`
	Optional bool   `json:"optional,omitempty" yaml:"optional,omitempty"`
}

// RuntimeComposition describes which separately installed backend Packages
// are active for one xalletd process. The kernel remains present even when a
// composition selects no provider Packages.
type RuntimeComposition struct {
	APIVersion           string                        `json:"apiVersion,omitempty" yaml:"apiVersion,omitempty"`
	Kind                 string                        `json:"kind,omitempty" yaml:"kind,omitempty"`
	ID                   string                        `json:"id,omitempty" yaml:"id,omitempty"`
	Revision             uint64                        `json:"revision,omitempty" yaml:"revision,omitempty"`
	Packages             []CompositionPackageReference `json:"packages,omitempty" yaml:"packages,omitempty"`
	Extensions           []extension.Selection         `json:"extensions,omitempty" yaml:"extensions,omitempty"`
	RequiredCapabilities []string                      `json:"requiredCapabilities,omitempty" yaml:"requiredCapabilities,omitempty"`
	Configured           bool                          `json:"-" yaml:"-"`
}

// RuntimeCompositionMutation is the control-plane request used to change the
// Package set for a running xalletd. ExpectedRevision makes concurrent
// operators explicit instead of silently replacing one another's intent.
type RuntimeCompositionMutation struct {
	Composition      RuntimeComposition `json:"composition"`
	ExpectedRevision *uint64            `json:"expectedRevision,omitempty"`
}

// RuntimeCompositionTransition records the durable boundary between a
// prepared Package generation and the desired composition it will serve.
// The snapshot is written before Package lifecycle changes begin, then the
// phase changes to durable in the same write as the new desired composition.
// A daemon restart can therefore discard an interrupted preparation or keep a
// fully persisted selection without guessing from live Package processes.
type RuntimeCompositionTransition struct {
	Previous         *RuntimeComposition `json:"previous,omitempty"`
	HadPrevious      bool                `json:"hadPrevious"`
	Next             RuntimeComposition  `json:"next"`
	ExpectedRevision uint64              `json:"expectedRevision"`
	Phase            string              `json:"phase"`
}

const (
	runtimeCompositionTransitionPrepared = "prepared"
	runtimeCompositionTransitionDurable  = "durable"
)

func sameRuntimeCompositionIntent(left, right RuntimeComposition) bool {
	left.Revision, right.Revision = 0, 0
	left.Configured, right.Configured = true, true
	return reflect.DeepEqual(left, right)
}

// DefaultRuntimeComposition supplies the product API as an explicit platform
// contribution without opting a fresh installation into a restrictive Package
// selection. A later persisted composition replaces this development default.
func DefaultRuntimeComposition(catalog Catalog) RuntimeComposition {
	composition := RuntimeComposition{APIVersion: "xallet.io/v1", Kind: "RuntimeComposition", ID: "default"}
	for _, manifest := range catalog.ExtensionEntries() {
		if !manifest.Default {
			continue
		}
		for _, contribution := range manifest.Contributions {
			if contribution.Point != extension.PointAPIInterface || !containsExtensionMode(manifest.Modes, extension.ModeCompiledIn) {
				continue
			}
			composition.Extensions = append(composition.Extensions, extension.Selection{
				ImplementationID: manifest.ID, ContributionID: contribution.ID,
				ContractVersion: contribution.ContractVersion, Mode: extension.ModeCompiledIn, Required: true,
			})
			break
		}
	}
	return composition
}

func containsExtensionMode(modes []extension.Mode, wanted extension.Mode) bool {
	for _, mode := range modes {
		if mode == wanted {
			return true
		}
	}
	return false
}

func (c RuntimeComposition) Enabled() bool {
	return c.Configured || len(c.Packages) > 0 || len(c.Extensions) > 0 || len(c.RequiredCapabilities) > 0
}

func cloneRuntimeComposition(value RuntimeComposition) RuntimeComposition {
	value.Packages = append([]CompositionPackageReference(nil), value.Packages...)
	value.Extensions = append([]extension.Selection(nil), value.Extensions...)
	for index := range value.Extensions {
		value.Extensions[index].Config = append([]byte(nil), value.Extensions[index].Config...)
	}
	value.RequiredCapabilities = append([]string(nil), value.RequiredCapabilities...)
	return value
}

// LoadRuntimeComposition loads XALLET_COMPOSITION when configured. An unset
// value retains discovered Package availability; xalletd then overlays the
// registry-declared DefaultRuntimeComposition interface contributions.
func LoadRuntimeComposition(root string) (RuntimeComposition, error) {
	path := strings.TrimSpace(os.Getenv("XALLET_COMPOSITION"))
	if path == "" {
		return RuntimeComposition{APIVersion: "xallet.io/v1", Kind: "RuntimeComposition", ID: "development"}, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		return RuntimeComposition{}, fmt.Errorf("read runtime composition %s: %w", path, err)
	}
	composition, err := parseRuntimeComposition(payload, path)
	if err != nil {
		return RuntimeComposition{}, err
	}
	composition.Configured = true
	return composition, nil
}

func parseRuntimeComposition(payload []byte, source string) (RuntimeComposition, error) {
	var document any
	if err := yaml.Unmarshal(payload, &document); err != nil {
		return RuntimeComposition{}, fmt.Errorf("%s: %w", source, err)
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return RuntimeComposition{}, fmt.Errorf("%s: normalize YAML: %w", source, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.DisallowUnknownFields()
	var composition RuntimeComposition
	if err := decoder.Decode(&composition); err != nil {
		return RuntimeComposition{}, fmt.Errorf("%s: %w", source, err)
	}
	if err := validateRuntimeComposition(composition); err != nil {
		return RuntimeComposition{}, fmt.Errorf("%s: %w", source, err)
	}
	return composition, nil
}

func validateRuntimeComposition(composition RuntimeComposition) error {
	if composition.APIVersion != "" && composition.APIVersion != "xallet.io/v1" {
		return fmt.Errorf("unsupported composition apiVersion %q", composition.APIVersion)
	}
	if composition.Kind != "" && composition.Kind != "RuntimeComposition" {
		return fmt.Errorf("unsupported composition kind %q", composition.Kind)
	}
	seen := make(map[string]struct{}, len(composition.Packages))
	for _, reference := range composition.Packages {
		id := strings.TrimSpace(reference.ID)
		if id == "" {
			return fmt.Errorf("composition Package id is required")
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("composition Package %q is selected more than once", id)
		}
		seen[id] = struct{}{}
	}
	selectedExtensions := make(map[string]struct{}, len(composition.Extensions))
	for _, selection := range composition.Extensions {
		if strings.TrimSpace(selection.ImplementationID) == "" || strings.TrimSpace(selection.ContributionID) == "" || strings.TrimSpace(selection.ContractVersion) == "" {
			return fmt.Errorf("composition extension implementationId, contributionId, and contractVersion are required")
		}
		if !selection.Required {
			return fmt.Errorf("composition extension %q must set required to true; optional extension selections are not implemented", selection.ImplementationID)
		}
		key := selection.ImplementationID + "\x00" + selection.ContributionID
		if _, exists := selectedExtensions[key]; exists {
			return fmt.Errorf("composition extension %q contribution %q is selected more than once", selection.ImplementationID, selection.ContributionID)
		}
		selectedExtensions[key] = struct{}{}
		if len(selection.Config) > 0 && !json.Valid(selection.Config) {
			return fmt.Errorf("composition extension %q config must be JSON", selection.ImplementationID)
		}
	}
	return nil
}

// PluginEntriesForComposition resolves the plugin Packages selected by a
// composition. It is intentionally a Catalog operation so the rest of the
// runtime receives an already-composed set and does not need provider logic.
func (c Catalog) PluginEntriesForComposition(composition RuntimeComposition) ([]PluginManifest, error) {
	entries := c.PluginEntries()
	if !composition.Configured && len(composition.Packages) == 0 {
		selectedExtensions := map[string]struct{}{}
		for _, selection := range composition.Extensions {
			selectedExtensions[selection.ImplementationID] = struct{}{}
		}
		if len(selectedExtensions) > 0 {
			filtered := make([]PluginManifest, 0, len(entries))
			for _, entry := range entries {
				if _, replaced := selectedExtensions[entry.ID]; !replaced {
					filtered = append(filtered, entry)
				}
			}
			entries = filtered
		}
		return entries, validateInterfaceSelection(entries)
	}
	if err := c.pluginTrust.VerifyPluginManifests(entries); err != nil {
		return nil, fmt.Errorf("verify selected Package trust: %w", err)
	}
	byID := make(map[string][]PluginManifest, len(entries))
	for _, entry := range entries {
		byID[entry.ID] = append(byID[entry.ID], entry)
	}
	for id := range byID {
		sort.Slice(byID[id], func(i, j int) bool {
			return comparePluginVersions(byID[id][i].Version, byID[id][j].Version) > 0
		})
	}

	selected := make(map[string]PluginManifest)
	visiting := make(map[string]bool)
	var selectPackage func(string, string, bool) error
	selectPackage = func(id, version string, optional bool) error {
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("composition Package id is required")
		}
		if existing, ok := selected[id]; ok {
			if !pluginVersionSatisfies(existing.Version, version) {
				return fmt.Errorf("Package %s is selected at %s but requires %s", id, existing.Version, version)
			}
			return nil
		}
		if visiting[id] {
			return fmt.Errorf("Package dependency cycle includes %s", id)
		}
		candidates := byID[id]
		var match *PluginManifest
		versionMatch := false
		untrustedMatch := false
		for index := range candidates {
			if !pluginVersionSatisfies(candidates[index].Version, version) {
				continue
			}
			versionMatch = true
			if packagePlatformCompatible(candidates[index].Platforms) {
				switch candidates[index].EffectiveTrust() {
				case PackageTrustUntrusted:
					untrustedMatch = true
					continue
				case PackageTrustLocal, PackageTrustTrusted:
				default:
					return fmt.Errorf("Package %s has unsupported trust level %q", id, candidates[index].Trust)
				}
				match = &candidates[index]
				break
			}
		}
		if match == nil {
			if optional {
				return nil
			}
			if versionMatch {
				if untrustedMatch {
					return fmt.Errorf("Package %s version %q is untrusted and cannot be activated by a composition", id, version)
				}
				return fmt.Errorf("Package %s version %q is incompatible with platform %s/%s", id, version, goruntime.GOOS, goruntime.GOARCH)
			}
			return fmt.Errorf("Package %s version %q is unavailable", id, version)
		}
		visiting[id] = true
		for _, requirement := range match.Requires {
			if strings.TrimSpace(requirement.PackageID) != "" {
				if err := selectPackage(requirement.PackageID, requirement.Version, false); err != nil {
					return err
				}
			}
		}
		visiting[id] = false
		selected[id] = *match
		return nil
	}

	for _, reference := range composition.Packages {
		if err := selectPackage(reference.ID, reference.Version, reference.Optional); err != nil {
			return nil, err
		}
	}
	for _, capability := range composition.RequiredCapabilities {
		capability = strings.TrimSpace(capability)
		if capability == "" {
			continue
		}
		found := false
		for _, entry := range selected {
			if compositionContainsString(entry.Provides, capability) {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("composition capability %q is unavailable", capability)
		}
	}
	for _, entry := range selected {
		for _, requirement := range entry.Requires {
			if capability := strings.TrimSpace(requirement.Capability); capability != "" {
				found := false
				for _, provider := range selected {
					if compositionContainsString(provider.Provides, capability) {
						found = true
						break
					}
				}
				if !found {
					return nil, fmt.Errorf("Package %s requires capability %q", entry.ID, capability)
				}
			}
			if requirement.Role != "" {
				found := false
				for _, provider := range selected {
					if packageRolePresent(provider.EffectiveRoles(), requirement.Role) {
						found = true
						break
					}
				}
				if !found {
					return nil, fmt.Errorf("Package %s requires role %q", entry.ID, requirement.Role)
				}
			}
		}
	}
	for _, entry := range selected {
		for _, conflict := range entry.Conflicts {
			if compositionConflictMatches(conflict, selected) {
				return nil, fmt.Errorf("Package %s conflicts with the selected composition requirement %s", entry.ID, describePackageRequirement(conflict))
			}
		}
	}
	result := make([]PluginManifest, 0, len(selected))
	for _, entry := range selected {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	if err := validateInterfaceSelection(result); err != nil {
		return nil, err
	}
	return result, nil
}

func compositionConflictMatches(conflict PackageRequirement, selected map[string]PluginManifest) bool {
	if packageID := strings.TrimSpace(conflict.PackageID); packageID != "" {
		entry, found := selected[packageID]
		if !found {
			return false
		}
		return strings.TrimSpace(conflict.Version) == "" || pluginVersionSatisfies(entry.Version, conflict.Version)
	}
	if capability := strings.TrimSpace(conflict.Capability); capability != "" {
		for _, entry := range selected {
			if compositionContainsString(entry.Provides, capability) || compositionContainsString(entry.Capabilities, capability) {
				return true
			}
		}
		return false
	}
	if conflict.Role != "" {
		for _, entry := range selected {
			if packageRolePresent(entry.EffectiveRoles(), conflict.Role) {
				return true
			}
		}
	}
	return false
}

func describePackageRequirement(requirement PackageRequirement) string {
	if requirement.PackageID != "" {
		if requirement.Version != "" {
			return requirement.PackageID + "@" + requirement.Version
		}
		return requirement.PackageID
	}
	if requirement.Capability != "" {
		return "capability " + requirement.Capability
	}
	return "role " + string(requirement.Role)
}

func compositionContainsString(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), wanted) {
			return true
		}
	}
	return false
}

func packagePlatformCompatible(platforms []string) bool {
	if len(platforms) == 0 {
		return true
	}
	currentOS := strings.ToLower(strings.TrimSpace(goruntime.GOOS))
	currentArch := strings.ToLower(strings.TrimSpace(goruntime.GOARCH))
	current := currentOS + "/" + currentArch
	for _, value := range platforms {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || value == "*" || value == "all" || value == current || value == currentOS || value == currentArch {
			return true
		}
	}
	return false
}
