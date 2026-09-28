package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"

	extensionhost "github.com/xallet/xallet/extensions/host"
	"github.com/xallet/xallet/extensions/httpbinding"
	httpinterface "github.com/xallet/xallet/interfaces/http"
	extension "github.com/xallet/xallet/protocol/extension"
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
	exclusiveOperations := map[string]string{}
	for _, selection := range composition.Extensions {
		if !selection.Required {
			return nil, fmt.Errorf("composition extension %q must set required to true; optional extension selections are not implemented", selection.ImplementationID)
		}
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
		contribution, _ := manifest.Descriptor().Contribution(selection.ContributionID)
		for _, operation := range contribution.ExclusiveHostOperations {
			owner := manifest.ID + "/" + contribution.ID
			if prior, alreadyReserved := exclusiveOperations[operation]; alreadyReserved {
				return nil, fmt.Errorf("extension contributions %s and %s both require exclusive host operation %s", prior, owner, operation)
			}
			exclusiveOperations[operation] = owner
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
	if s.extensionFactoryResolver != nil {
		return s.extensionFactoryResolver(manifest, selection)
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

type runtimeExtensionPlan struct {
	registrations []extensionhost.Registration
	httpPlan      *externalInterfacePlan
}

// planRuntimeExtensions resolves every selected contribution and reserves its
// host-facing resources before any candidate extension is initialized.
func (s *Server) planRuntimeExtensions(composition RuntimeComposition) (runtimeExtensionPlan, error) {
	registrations, err := s.extensionRegistrations(composition)
	if err != nil {
		return runtimeExtensionPlan{}, err
	}
	httpPlan, err := s.planExtensionHTTP(registrations)
	if err != nil {
		return runtimeExtensionPlan{}, err
	}
	return runtimeExtensionPlan{registrations: registrations, httpPlan: httpPlan}, nil
}

// extensionHTTPBinding is the current api-interface contribution binding. It
// exposes a fixed declarative mount before activation, allowing the kernel to
// reject conflicts without asking a candidate extension to run first.
type extensionHTTPBinding interface {
	Plugin() httpinterface.Plugin
}

func (s *Server) planExtensionHTTP(registrations []extensionhost.Registration) (*externalInterfacePlan, error) {
	plugins := make([]InterfacePlugin, 0)
	for _, registration := range registrations {
		descriptor := registration.Factory.Descriptor()
		contribution, found := descriptor.Contribution(registration.Selection.ContributionID)
		if !found || contribution.Point != extension.PointAPIInterface {
			continue
		}
		if !extensionDeclaresHostOperation(contribution, "interface.http") {
			return nil, fmt.Errorf("selected extension %s does not declare interface.http host access", descriptor.ID)
		}
		binding, ok := registration.Factory.(extensionHTTPBinding)
		if !ok {
			return nil, fmt.Errorf("selected extension %s does not declare an HTTP interface mount", descriptor.ID)
		}
		plugin := binding.Plugin()
		if plugin == nil {
			return nil, fmt.Errorf("selected extension %s has no HTTP interface plugin", descriptor.ID)
		}
		plugins = append(plugins, plugin)
	}
	return s.planExternalExtensionInterfaces(plugins)
}

func extensionDeclaresHostOperation(contribution extension.Contribution, operation string) bool {
	for _, declared := range contribution.HostOperations {
		if declared == operation {
			return true
		}
	}
	return false
}

// ApplyRuntimeExtensions activates a coherent extension generation. It is
// called on startup and inside the composition persistence boundary. Current
// Package-manifest interface selection is only used when no extension is
// selected, avoiding any automatic conversion between the two planes.
func (s *Server) ApplyRuntimeExtensions(ctx context.Context, composition RuntimeComposition) error {
	if s == nil || s.extensionHost == nil {
		return errors.New("extension host is unavailable")
	}
	if err := validateRuntimeComposition(composition); err != nil {
		return err
	}
	plan, err := s.planRuntimeExtensions(composition)
	if err != nil {
		return err
	}
	prepared, err := s.prepareRuntimeExtensionPlan(ctx, plan)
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
	if plan.httpPlan == nil {
		// Transitional Package-manifest HTTP selection remains authoritative when
		// this composition does not select a platform interface extension.
		return nil
	}
	s.publishExternalInterfacePlan(plan.httpPlan)
	return nil
}

func (s *Server) prepareRuntimeExtensionPlan(ctx context.Context, plan runtimeExtensionPlan) (*extensionhost.Prepared, error) {
	return s.extensionHost.Prepare(ctx, plan.registrations)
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
