package runtime

import (
	"fmt"
	"strings"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// validateRunnerImplementation is the bridge between a declarative registry
// service and the selected Package composition. A service runner describes
// the execution shape in DriverKind; ImplementationPackage names the
// independently installed Package that owns the mechanics. This check keeps
// a service from silently falling back to a built-in provider when it has
// explicitly selected a Package.
func (s *Supervisor) validateRunnerImplementation(driver *Driver) error {
	if driver == nil || strings.TrimSpace(driver.ImplementationPackage) == "" {
		return nil
	}
	if s == nil {
		return fmt.Errorf("runner implementation cannot be resolved without a Supervisor")
	}

	implementation := strings.TrimSpace(driver.ImplementationPackage)
	role, kind, supported := runnerImplementationContract(driver.Kind)
	if !supported {
		return fmt.Errorf("Package %q cannot implement unsupported runner shape %q", implementation, driver.Kind)
	}
	s.packageSelectionMu.RLock()
	compositionConfigured := s.compositionConfigured
	s.packageSelectionMu.RUnlock()
	plugin, found := s.resolveExecutionPlugin(implementation, "", driver.PluginVersion, role)
	if !found || plugin == nil {
		// An unset RuntimeComposition is the development composition. It keeps
		// injected in-memory adapters available for local tests and development
		// without making the registry implementation reference optional. An
		// explicit composition remains strict: its implementation must be active.
		if !compositionConfigured {
			return nil
		}
		return fmt.Errorf("runner implementation Package %q is not selected", implementation)
	}
	if !packageRolePresent(packageRolesFromStrings(plugin.Descriptor().Roles), role) {
		return fmt.Errorf("runner implementation Package %q does not declare the %s role", implementation, role)
	}
	if !containsPluginKind(plugin.Descriptor().Kinds, kind) {
		return fmt.Errorf("runner implementation Package %q is not a %s Package", implementation, kind)
	}

	if compositionConfigured {
		switch driver.Kind {
		case DriverOCI, DriverDevContainer:
			if !strings.EqualFold(strings.TrimSpace(s.ociManagerPackageID), implementation) {
				return fmt.Errorf("runner implementation Package %q is not the selected Container Manager Package", implementation)
			}
		case DriverVirtualMachine:
			if !strings.EqualFold(strings.TrimSpace(s.virtualizerPackageID), implementation) {
				return fmt.Errorf("runner implementation Package %q is not the selected Virtualizer Organizer Package", implementation)
			}
		}
	}
	return nil
}

func runnerImplementationContract(kind DriverKind) (PackageRole, pluginprotocol.Kind, bool) {
	switch kind {
	case DriverProcess:
		return PackageRoleWorker, pluginprotocol.KindWorker, true
	case DriverScriptedLoad:
		return PackageRoleWorker, pluginprotocol.KindWorker, true
	case DriverPackageInstall:
		return PackageRoleManager, pluginprotocol.KindManager, true
	case DriverOCI, DriverDevContainer:
		return PackageRoleManager, pluginprotocol.KindManager, true
	case DriverVirtualMachine, DriverDeployCommand:
		return PackageRoleOrganizer, pluginprotocol.KindOrganizer, true
	default:
		return "", "", false
	}
}

func provisioningRunner(kind DriverKind) bool {
	return kind == DriverScriptedLoad || kind == DriverPackageInstall
}

func provisioningRunnerMessage(kind DriverKind) string {
	if kind == DriverPackageInstall {
		return "package-install runner is provisioning-only; use the Builder Installer Organizer Item"
	}
	return "scripted-load runner is provisioning-only; use the Builder Installer Organizer Item"
}
