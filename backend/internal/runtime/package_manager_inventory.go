package runtime

import (
	"context"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/installerprobe"
)

// discoverPackageManagers is the explicitly unconfigured development
// fallback. Native executable discovery and output parsing stay in the public
// Installer Probe SDK, so xalletd only translates normalized observations into
// its host graph types.
func discoverPackageManagers(ctx context.Context) ([]HostRuntimePackage, []HostRuntimeInstallation, []HostRuntimeRelation) {
	if ctx == nil {
		ctx = context.Background()
	}
	probeContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	observation := installerprobe.New(installerprobe.Config{}).Observe(probeContext)
	return runtimeInstallerObservation(observation, time.Now().UTC())
}

func packageManagerPackageID(id string) string { return "package:manager/" + id }

func runtimeInstallerObservation(observation pluginprotocol.Observation, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeInstallation, []HostRuntimeRelation) {
	managers := make([]HostRuntimePackage, 0, len(observation.Packages))
	for _, observed := range observation.Packages {
		if observed.ID == "" {
			continue
		}
		managers = append(managers, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: observedPackageRoles(observed.Roles, PackageRoleManager), SourceKind: firstNonEmpty(observed.SourceKind, observed.Kind), Version: observed.Version,
			Capabilities: uniqueSortedStrings(observed.Capabilities), Ownership: "observed", Status: observed.Status,
			ObservedAt: observedAt,
		})
	}
	installations := make([]HostRuntimeInstallation, 0, len(observation.Installations))
	for _, observed := range observation.Installations {
		if observed.ID == "" || observed.PackageID == "" || observed.Name == "" {
			continue
		}
		installations = append(installations, HostRuntimeInstallation{
			Schema: "xallet.runtime.installation.v1", ID: observed.ID, PackageID: observed.PackageID,
			Name: observed.Name, Version: observed.Version, Status: observed.Status, ObservedAt: observedAt,
		})
	}
	relations := make([]HostRuntimeRelation, 0, len(observation.Relations))
	for _, observed := range observation.Relations {
		if observed.From == "" || observed.To == "" || observed.Kind == "" {
			continue
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: observed.From, To: observed.To, Kind: observed.Kind,
			Evidence: append([]string(nil), observed.Evidence...), Confidence: observed.Confidence, ObservedAt: observedAt,
		})
	}
	return managers, installations, relations
}
