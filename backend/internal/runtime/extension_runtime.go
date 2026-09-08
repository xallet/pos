package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"

	extensionhost "github.com/akive/xallet/backend/extensions/host"
	"github.com/akive/xallet/backend/extensions/httpbinding"
	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	extension "github.com/akive/xallet/backend/protocol/extension"
)

// serverExtensionAdmission is deliberately local and narrow for the first
// binding. Static registry membership, exact descriptor identity, platform,
// and an explicit compiled-in factory are all required before initialization.
// It grants no Entity authority or host operation by itself.
type serverExtensionAdmission struct{ server *Server }

func (a serverExtensionAdmission) AdmitExtension(_ context.Context, descriptor extension.Descriptor, selection extension.Selection) error {
	if a.server == nil {
		return errors.New("extension host is unavailable")
	}
	manifest, found := a.server.catalog.Extension(descriptor.ID)
	if !found || manifest.Version != descriptor.Version || !sameExtensionDescriptor(manifest.Descriptor(), descriptor) {
		return errors.New("extension is not declared by the local registry")
	}
	if !extensionPlatformSupported(manifest.Platforms) {
		return errors.New("extension is unavailable on this platform")
	}
	if selection.Mode != extension.ModeCompiledIn {
		return errors.New("extension execution mode is not implemented")
	}
	return nil
}

func sameExtensionDescriptor(left, right extension.Descriptor) bool {
	encodedLeft, leftErr := json.Marshal(left)
	encodedRight, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(encodedLeft) == string(encodedRight)
}

func extensionPlatformSupported(platforms []string) bool {
	if len(platforms) == 0 {
		return true
	}
	for _, platform := range platforms {
		if strings.EqualFold(platform, runtime.GOOS) {
			return true
		}
	}
	return false
}

func (s *Server) extensionRegistrations(composition RuntimeComposition) ([]extensionhost.Registration, error) {
	registrations := make([]extensionhost.Registration, 0, len(composition.Extensions))
	for _, selection := range composition.Extensions {
		manifest, found := s.catalog.Extension(selection.ImplementationID)
		if !found {
			return nil, fmt.Errorf("composition extension %q is unavailable", selection.ImplementationID)
		}
		if !extensionPlatformSupported(manifest.Platforms) {
			return nil, fmt.Errorf("composition extension %q is unavailable on this platform", selection.ImplementationID)
		}
		if err := selection.ValidateAgainst(manifest.Descriptor()); err != nil {
			return nil, err
		}
		if err := validateExtensionConfig(manifest, selection.Config); err != nil {
			return nil, err
		}
		factory, err := s.compiledExtensionFactory(manifest, selection)
		if err != nil {
			return nil, err
		}
		registrations = append(registrations, extensionhost.Registration{Factory: factory, Selection: selection})
	}
	return registrations, nil
}

func (s *Server) compiledExtensionFactory(manifest ExtensionManifest, selection extension.Selection) (extensionhost.Factory, error) {
	if selection.Mode != extension.ModeCompiledIn {
		return nil, fmt.Errorf("extension %s mode %q is not implemented", manifest.ID, selection.Mode)
	}
	if len(selection.Config) > 0 && string(selection.Config) != "{}" {
		return nil, fmt.Errorf("extension %s does not accept configuration", manifest.ID)
	}
	switch manifest.ID {
	case "xallet.io/api-v1":
		if selection.ContributionID != httpbinding.ContributionID {
			return nil, fmt.Errorf("extension %s contribution %q is not implemented", manifest.ID, selection.ContributionID)
		}
		return httpbinding.New(manifest.Descriptor(), NewV1InterfacePlugin())
	default:
		return nil, fmt.Errorf("extension %s has no compiled-in factory", manifest.ID)
	}
}

// ApplyRuntimeExtensions activates a coherent extension generation. It is
// called on startup and inside the composition persistence boundary. Current
// Package-manifest interface selection is only used when no extension is
// selected, avoiding any automatic conversion between the two planes.
func (s *Server) ApplyRuntimeExtensions(ctx context.Context, composition RuntimeComposition) error {
	if s == nil || s.extensionHost == nil {
		return errors.New("extension host is unavailable")
	}
	prepared, err := s.prepareRuntimeExtensions(ctx, composition)
	if err != nil {
		return err
	}
	if err := prepared.Commit(ctx); err != nil {
		// A cleanup failure cannot make the newly published generation unsafe:
		// it is fenced already. Surface it to the caller for audit/logging while
		// retaining the new active selection.
		s.recordExtensionLifecycleWarning(err)
	}
	s.activeExtensionSelections = cloneExtensionSelections(composition.Extensions)
	if len(composition.Extensions) == 0 {
		// Transitional Package-manifest HTTP selection remains authoritative when
		// this composition does not select a platform interface extension.
		return nil
	}
	return s.publishExtensionHTTP()
}

func (s *Server) prepareRuntimeExtensions(ctx context.Context, composition RuntimeComposition) (*extensionhost.Prepared, error) {
	registrations, err := s.extensionRegistrations(composition)
	if err != nil {
		return nil, err
	}
	return s.extensionHost.Prepare(ctx, registrations)
}

func (s *Server) publishExtensionHTTP() error {
	if s == nil || s.extensionHost == nil {
		return nil
	}
	plugins := make([]InterfacePlugin, 0)
	prefixes, ids := map[string]struct{}{}, map[string]struct{}{}
	for _, selection := range s.activeExtensionSelections {
		if selection.ContributionID != httpbinding.ContributionID {
			continue
		}
		runtime, found := s.extensionHost.RuntimeFor(selection.ImplementationID, selection.ContributionID)
		if !found {
			return fmt.Errorf("selected extension %s is not active", selection.ImplementationID)
		}
		binding, ok := runtime.(interface{ Plugin() httpinterface.Plugin })
		if !ok {
			return fmt.Errorf("selected extension %s does not provide HTTP routes", selection.ImplementationID)
		}
		plugin := binding.Plugin()
		if plugin == nil {
			return fmt.Errorf("selected extension %s has no HTTP plugin", selection.ImplementationID)
		}
		plugins = append(plugins, plugin)
		prefixes[plugin.Descriptor().Prefix] = struct{}{}
		ids[plugin.Descriptor().ID] = struct{}{}
	}
	s.replaceExternalInterfaces(plugins, prefixes, ids)
	return nil
}

func cloneExtensionSelections(values []extension.Selection) []extension.Selection {
	cloned := append([]extension.Selection(nil), values...)
	for index := range cloned {
		cloned[index].Config = append([]byte(nil), cloned[index].Config...)
	}
	return cloned
}

// ExtensionStatus is the safe control-plane projection of a platform
// extension. It intentionally excludes config, artifacts, paths, handles,
// tokens, and provider diagnostics.
type ExtensionStatus struct {
	ID            string   `json:"id"`
	Version       string   `json:"version"`
	Available     bool     `json:"available"`
	Selected      bool     `json:"selected"`
	Active        bool     `json:"active"`
	Contributions []string `json:"contributions"`
	Modes         []string `json:"modes"`
	Warnings      []string `json:"warnings,omitempty"`
}

func (s *Server) ExtensionStatuses() []ExtensionStatus {
	if s == nil {
		return nil
	}
	selected := map[string]bool{}
	for _, value := range s.RuntimeComposition().Extensions {
		selected[value.ImplementationID+":"+value.ContributionID] = true
	}
	active := map[string]bool{}
	if s.extensionHost != nil {
		for _, value := range s.extensionHost.Active() {
			active[value.Descriptor.ID+":"+value.Selection.ContributionID] = value.Ready
		}
	}
	s.extensionStatusMu.Lock()
	warnings := append([]string(nil), s.extensionLifecycleWarnings...)
	s.extensionStatusMu.Unlock()
	result := make([]ExtensionStatus, 0, len(s.catalog.ExtensionEntries()))
	for _, manifest := range s.catalog.ExtensionEntries() {
		contributions := make([]string, 0, len(manifest.Contributions))
		for _, contribution := range manifest.Contributions {
			contributions = append(contributions, contribution.ID)
		}
		modes := make([]string, len(manifest.Modes))
		for index, mode := range manifest.Modes {
			modes[index] = string(mode)
		}
		status := ExtensionStatus{ID: manifest.ID, Version: manifest.Version, Available: extensionPlatformSupported(manifest.Platforms), Contributions: contributions, Modes: modes}
		for _, contribution := range contributions {
			key := manifest.ID + ":" + contribution
			status.Selected = status.Selected || selected[key]
			status.Active = status.Active || active[key]
		}
		if status.Selected || status.Active {
			status.Warnings = warnings
		}
		result = append(result, status)
	}
	return result
}

func (s *Server) recordExtensionLifecycleWarning(err error) {
	if s == nil || err == nil {
		return
	}
	s.extensionStatusMu.Lock()
	defer s.extensionStatusMu.Unlock()
	message := err.Error()
	for _, existing := range s.extensionLifecycleWarnings {
		if existing == message {
			return
		}
	}
	s.extensionLifecycleWarnings = append(s.extensionLifecycleWarnings, message)
}
