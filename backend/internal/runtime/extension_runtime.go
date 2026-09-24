package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

type unavailableExtensionFactory struct {
	descriptor extension.Descriptor
	err        error
}

func (f unavailableExtensionFactory) Descriptor() extension.Descriptor { return f.descriptor }
func (f unavailableExtensionFactory) Activate(context.Context, extensionhost.Instance) (extensionhost.Runtime, error) {
	if f.err == nil {
		return nil, errors.New("extension is unavailable")
	}
	return nil, f.err
}

func optionalExtensionFailure(manifest ExtensionManifest, selection extension.Selection, err error) extensionhost.Registration {
	return extensionhost.Registration{Factory: unavailableExtensionFactory{descriptor: manifest.Descriptor(), err: err}, Selection: selection}
}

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
	if selection.Mode != extension.ModeCompiledIn && selection.Mode != extension.ModeProcessIPC && selection.Mode != extension.ModeProcessStdio {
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

func (s *Server) extensionRegistrations(ctx context.Context, composition RuntimeComposition) ([]extensionhost.Registration, error) {
	registrations := make([]extensionhost.Registration, 0, len(composition.Extensions))
	routes := map[string]string{}
	for _, selection := range composition.Extensions {
		manifest, found := s.catalog.Extension(selection.ImplementationID)
		if !found {
			return nil, fmt.Errorf("composition extension %q is unavailable", selection.ImplementationID)
		}
		if !extensionPlatformSupported(manifest.Platforms) {
			if !selection.Required {
				registrations = append(registrations, optionalExtensionFailure(manifest, selection, errors.New("extension is unavailable on this platform")))
				continue
			}
			return nil, fmt.Errorf("composition extension %q is unavailable on this platform", selection.ImplementationID)
		}
		if err := selection.ValidateAgainst(manifest.Descriptor()); err != nil {
			return nil, err
		}
		if err := validateExtensionConfig(manifest, selection.Config); err != nil {
			if !selection.Required {
				registrations = append(registrations, optionalExtensionFailure(manifest, selection, err))
				continue
			}
			return nil, err
		}
		factory, err := s.extensionFactory(ctx, manifest, selection)
		if err != nil {
			if !selection.Required {
				registrations = append(registrations, optionalExtensionFailure(manifest, selection, err))
				continue
			}
			return nil, err
		}
		if binding, ok := factory.(*httpbinding.Factory); ok {
			prefix := binding.Plugin().Descriptor().Prefix
			if owner, exists := routes[prefix]; exists {
				if !selection.Required {
					registrations = append(registrations, optionalExtensionFailure(manifest, selection, fmt.Errorf("HTTP route prefix %q conflicts with %s", prefix, owner)))
					continue
				}
				return nil, fmt.Errorf("HTTP route prefix %q conflicts between %s and %s", prefix, owner, selection.ImplementationID)
			}
			routes[prefix] = selection.ImplementationID
		}
		if binding, ok := factory.(*httpbinding.ProcessFactory); ok {
			prefix := binding.Prefix()
			if owner, exists := routes[prefix]; exists {
				if !selection.Required {
					registrations = append(registrations, optionalExtensionFailure(manifest, selection, fmt.Errorf("HTTP route prefix %q conflicts with %s", prefix, owner)))
					continue
				}
				return nil, fmt.Errorf("HTTP route prefix %q conflicts between %s and %s", prefix, owner, selection.ImplementationID)
			}
			routes[prefix] = selection.ImplementationID
		}
		if binding, ok := factory.(*httpbinding.StdioFactory); ok {
			prefix := binding.Prefix()
			if owner, exists := routes[prefix]; exists {
				if !selection.Required {
					registrations = append(registrations, optionalExtensionFailure(manifest, selection, fmt.Errorf("HTTP route prefix %q conflicts with %s", prefix, owner)))
					continue
				}
				return nil, fmt.Errorf("HTTP route prefix %q conflicts between %s and %s", prefix, owner, selection.ImplementationID)
			}
			routes[prefix] = selection.ImplementationID
		}
		registrations = append(registrations, extensionhost.Registration{Factory: factory, Selection: selection})
	}
	return registrations, nil
}

func defaultCompiledExtensionFactories() map[string]CompiledExtensionFactory {
	return map[string]CompiledExtensionFactory{
		"http-v1": func(_ context.Context, manifest ExtensionManifest, _ extension.Selection) (extensionhost.Factory, error) {
			return httpbinding.New(manifest.Descriptor(), NewV1InterfacePlugin())
		},
		"http-legacy": func(_ context.Context, manifest ExtensionManifest, _ extension.Selection) (extensionhost.Factory, error) {
			return httpbinding.New(manifest.Descriptor(), NewLegacyCompatibilityInterfacePlugin())
		},
	}
}

func (s *Server) extensionFactory(ctx context.Context, manifest ExtensionManifest, selection extension.Selection) (extensionhost.Factory, error) {
	if selection.Mode != extension.ModeCompiledIn && selection.Mode != extension.ModeProcessIPC && selection.Mode != extension.ModeProcessStdio {
		return nil, fmt.Errorf("extension %s mode %q is not implemented", manifest.ID, selection.Mode)
	}
	contribution, found := extensionContribution(manifest, selection.ContributionID)
	if !found {
		return nil, fmt.Errorf("extension %s contribution %q is unavailable", manifest.ID, selection.ContributionID)
	}
	if selection.Mode == extension.ModeCompiledIn {
		if contribution.Point != extension.PointAPIInterface {
			return nil, fmt.Errorf("extension %s contribution %q has no compiled-in binding", manifest.ID, selection.ContributionID)
		}
		s.compiledExtensionFactoryMu.RLock()
		factory := s.compiledExtensionFactories[manifest.Driver]
		s.compiledExtensionFactoryMu.RUnlock()
		if factory == nil {
			return nil, fmt.Errorf("extension %s driver %q has no compiled-in binding", manifest.ID, manifest.Driver)
		}
		return factory(ctx, manifest, selection)
	}
	if contribution.Point != extension.PointAPIInterface || !containsStringFold(contribution.HostOperations, "interface.http") {
		return nil, fmt.Errorf("extension %s contribution %q has no process HTTP binding", manifest.ID, selection.ContributionID)
	}
	if selection.Mode == extension.ModeProcessIPC || selection.Mode == extension.ModeProcessStdio {
		prefix, err := extensionHTTPPrefix(selection.Config)
		if err != nil {
			return nil, err
		}
		executable, err := s.extensionExecutable(ctx, manifest)
		if err != nil {
			return nil, err
		}
		environment := map[string]string{}
		if containsFacadeHostOperation(contribution.HostOperations) {
			facadeEndpoint, err := packageIPCEndpoint(s.supervisor.ipcRoot, "interface-facade")
			if err != nil {
				return nil, err
			}
			environment["XALLET_INTERFACE_FACADE_ENDPOINT"] = facadeEndpoint
		}
		if selection.Mode == extension.ModeProcessStdio {
			return httpbinding.NewStdioWithEnvironment(manifest.Descriptor(), executable, manifest.Args, prefix, environment)
		}
		endpoint, err := packageIPCEndpoint(s.supervisor.ipcRoot, "extension-"+manifest.ID)
		if err != nil {
			return nil, err
		}
		return httpbinding.NewProcessWithEnvironment(manifest.Descriptor(), executable, manifest.Args, endpoint, prefix, environment)
	}
	return nil, fmt.Errorf("extension %s mode %q is not implemented", manifest.ID, selection.Mode)
}

func containsFacadeHostOperation(operations []string) bool {
	for _, operation := range operations {
		if strings.HasPrefix(operation, "interface.facade.") {
			return true
		}
	}
	return false
}

func extensionContribution(manifest ExtensionManifest, contributionID string) (extension.Contribution, bool) {
	for _, contribution := range manifest.Contributions {
		if contribution.ID == contributionID {
			return contribution, true
		}
	}
	return extension.Contribution{}, false
}

// extensionExecutable resolves only a declared filename from the installed
// Package layout. Registry data cannot make the Kernel execute an arbitrary
// path or search PATH.
func (s *Server) extensionExecutable(ctx context.Context, manifest ExtensionManifest) (string, error) {
	executable := strings.TrimSpace(manifest.Executable)
	artifact, hasArtifact := extensionArtifactForHost(manifest)
	if executable == "" && hasArtifact {
		executable = strings.TrimSpace(artifact.Executable)
	}
	if executable == "" {
		return "", fmt.Errorf("extension %s has no process executable", manifest.ID)
	}
	if filepath.Base(executable) != executable {
		return "", fmt.Errorf("extension %s executable must be a filename", manifest.ID)
	}
	for _, root := range []string{
		filepath.Join(s.supervisor.root, "dist", "packages"),
		filepath.Join(s.supervisor.root, "packages"),
	} {
		candidate := filepath.Join(root, executable)
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			if hasArtifact {
				if err := verifyPluginChecksum(candidate, artifact.SHA256); err != nil {
					return "", fmt.Errorf("verify local extension %s: %w", manifest.ID, err)
				}
			}
			return candidate, nil
		}
	}
	if !hasArtifact || strings.TrimSpace(artifact.URL) == "" {
		return "", fmt.Errorf("extension %s executable %q is not installed", manifest.ID, executable)
	}
	cachePath, err := extensionArtifactCachePath(s.supervisor.root, manifest, artifact)
	if err != nil {
		return "", err
	}
	if info, statErr := os.Stat(cachePath); statErr == nil && !info.IsDir() {
		if verifyErr := verifyPluginChecksum(cachePath, artifact.SHA256); verifyErr == nil {
			return cachePath, nil
		}
	}
	payload, err := fetchRegistryPayload(ctx, defaultRegistryHTTPClient(), artifact.URL)
	if err != nil {
		return "", fmt.Errorf("download extension %s: %w", manifest.ID, err)
	}
	if err := verifyPluginBytes(payload, artifact.SHA256); err != nil {
		return "", fmt.Errorf("verify extension %s: %w", manifest.ID, err)
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o700); err != nil {
		return "", fmt.Errorf("create extension cache: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(cachePath), ".extension-*")
	if err != nil {
		return "", fmt.Errorf("create extension cache file: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if _, err := temporary.Write(payload); err != nil {
		temporary.Close()
		return "", fmt.Errorf("write extension cache: %w", err)
	}
	if err := temporary.Chmod(0o700); err != nil {
		temporary.Close()
		return "", fmt.Errorf("set extension permissions: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close extension cache: %w", err)
	}
	if err := os.Rename(temporaryName, cachePath); err != nil {
		return "", fmt.Errorf("install extension: %w", err)
	}
	return cachePath, nil
}

func extensionHTTPPrefix(config json.RawMessage) (string, error) {
	if len(config) == 0 {
		return "", errors.New("process HTTP extension requires config.prefix")
	}
	var value struct {
		Prefix string `json:"prefix"`
	}
	if err := json.Unmarshal(config, &value); err != nil {
		return "", err
	}
	prefix := strings.TrimRight(strings.TrimSpace(value.Prefix), "/")
	if prefix == "" || !strings.HasPrefix(prefix, "/") {
		return "", errors.New("process HTTP extension requires config.prefix")
	}
	return prefix, nil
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
	registrations, err := s.extensionRegistrations(ctx, composition)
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
			if !selection.Required {
				continue
			}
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
	failures := map[string]string{}
	if s.extensionHost != nil {
		for _, value := range s.extensionHost.Active() {
			active[value.Descriptor.ID+":"+value.Selection.ContributionID] = value.Ready
		}
		failures = s.extensionHost.Failures()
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
			status.Warnings = append(status.Warnings, warnings...)
		}
		for _, contribution := range contributions {
			if reason := failures[manifest.ID+":"+contribution]; reason != "" {
				status.Warnings = append(status.Warnings, reason)
			}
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
