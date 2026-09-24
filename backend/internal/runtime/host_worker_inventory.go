package runtime

import (
	"sort"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

const localRuntimePackageID = "package:organizer/xalletd"

// observeLocalRuntimeWorkers projects software that Xallet already owns into
// the Computer graph. It deliberately does not publish arbitrary host process
// names or command lines: unmanaged host processes remain aggregate telemetry.
func observeLocalRuntimeWorkers(store *Store, nodeID string, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeWorker, []HostRuntimeRelation) {
	packages := []HostRuntimePackage{{
		Schema: "xallet.runtime.package.v1", ID: localRuntimePackageID, Name: "Xallet Runtime",
		Roles: []PackageRole{PackageRoleOrganizer, PackageRoleManager, PackageRoleWorker}, SourceKind: "system",
		Capabilities: []string{"computer.inventory", "process.monitor", "process.supervise", "pocket.reconcile"},
		Ownership:    "managed", Status: "available", ObservedAt: observedAt,
	}}
	workers := []HostRuntimeWorker{{
		Schema: "xallet.runtime.worker.v1", ID: "worker:xalletd/" + runtimeIdentifierSegment(nodeID),
		PackageID: localRuntimePackageID, ManagerPackageID: localRuntimePackageID,
		Status: string(StatusRunning), Health: string(HealthHealthy), Ownership: "managed", ObservedAt: observedAt,
	}}
	relations := []HostRuntimeRelation{{
		Schema: "xallet.runtime.relation.v1", From: localRuntimePackageID, To: workers[0].ID,
		Kind: packageRelationCreates, Evidence: []string{"xallet.runtime"}, Confidence: "high", ObservedAt: observedAt,
	}}
	if store == nil {
		return packages, workers, relations
	}
	for _, state := range store.List() {
		if state.Status != StatusRunning {
			continue
		}
		workerPackageID := runtimeWorkerPackageID(store, state)
		if state.Process == nil && workerPackageID == "" {
			continue
		}
		serviceID := strings.TrimSpace(state.ServiceID)
		if serviceID == "" {
			serviceID = state.LoadID
		}
		packageID := workerPackageID
		sourceKind := "worker"
		installedBy := ""
		status := "active"
		if packageID == "" {
			packageID = "package:worker/process/" + runtimeIdentifierSegment(serviceID)
			sourceKind = "process"
			installedBy = localRuntimePackageID
			status = "available"
		}
		name := serviceID
		capabilities := []string{"worker.active"}
		if sourceKind == "process" {
			capabilities = []string{"process.direct"}
		}
		if manifest, found := store.catalog.GetByServiceID(state.ServiceID); found {
			if strings.TrimSpace(manifest.Name) != "" {
				name = manifest.Name
			}
			capabilities = uniqueSortedStrings(append(capabilities, manifest.Capabilities...))
		}
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: packageID, Name: name,
			Roles: []PackageRole{PackageRoleWorker}, SourceKind: sourceKind, InstalledBy: installedBy,
			Capabilities: capabilities, Ownership: "managed", Status: status, ObservedAt: observedAt,
		})
		workerID := store.WorkerIDForLoad(state.LoadID)
		health := string(state.Health.Status)
		if health == "" {
			health = string(HealthUnknown)
		}
		workers = append(workers, HostRuntimeWorker{
			Schema: "xallet.runtime.worker.v1", ID: workerID, PackageID: packageID, BuilderPackageID: state.BuilderPackageID, ManagerPackageID: localRuntimePackageID,
			Status: string(state.Status), Health: health, Ownership: "managed", ObservedAt: observedAt,
		})
		relations = append(relations,
			HostRuntimeRelation{Schema: "xallet.runtime.relation.v1", From: localRuntimePackageID, To: packageID, Kind: packageRelationObserves, Evidence: []string{"load.state"}, Confidence: "high", ObservedAt: observedAt},
			HostRuntimeRelation{Schema: "xallet.runtime.relation.v1", From: packageID, To: workerID, Kind: packageRelationCreates, Evidence: []string{"load.state"}, Confidence: "high", ObservedAt: observedAt},
		)
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(workers, func(i, j int) bool { return workers[i].ID < workers[j].ID })
	return packages, workers, relations
}

// runtimeWorkerPackageID returns the actual Worker Package selected by a
// running Load. Package-backed Workers have no host process state because the
// Package owns their execution boundary; direct process Loads intentionally
// return an empty ID and keep the privacy-safe fallback projection below.
func runtimeWorkerPackageID(store *Store, state State) string {
	if store == nil {
		return ""
	}
	manifest, found := store.GetRuntimeManifest(state.LoadID)
	if !found {
		return ""
	}
	target, found := manifest.Hosts[state.Host]
	if !found || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverProcess {
		return ""
	}
	if targetPackageID := strings.TrimSpace(target.Driver.TargetPackage); targetPackageID != "" {
		return targetPackageID
	}
	return strings.TrimSpace(target.Driver.Package)
}

// workerBuilderPackageRelations projects declared Builder dependencies into
// the Computer graph. A Builder hosts a Worker Package; the live Worker
// remains created by that Worker Package. This keeps execution dependency
// separate from the Manager-created Container boundary.
func workerBuilderPackageRelations(packages []HostRuntimePackage, workersObserved []HostRuntimeWorker, observedAt time.Time) []HostRuntimeRelation {
	builders := make([]HostRuntimePackage, 0)
	workers := make([]HostRuntimeWorker, 0, len(workersObserved))
	for _, pkg := range packages {
		switch {
		case packageHasRole(pkg, PackageRoleBuilder):
			builders = append(builders, pkg)
		}
	}
	workers = append(workers, workersObserved...)
	relations := make([]HostRuntimeRelation, 0)
	for _, worker := range workers {
		workerPackage, found := findRuntimePackage(packages, worker.PackageID)
		if !found {
			continue
		}
		requirements, err := builderRequirementsForCapabilities(workerPackage.Capabilities)
		if err != nil || len(requirements) == 0 {
			continue
		}
		for _, builder := range builders {
			if worker.BuilderPackageID != "" && builder.ID != worker.BuilderPackageID {
				continue
			}
			matched := false
			for _, requirement := range requirements {
				if containsStringValue(builder.Capabilities, requirement.Capability) && packagekernel.VersionSatisfies(builder.Version, requirement.Version) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			relations = append(relations, HostRuntimeRelation{
				Schema: "xallet.runtime.relation.v1", From: builder.ID, To: workerPackage.ID,
				Kind: packageRelationHosts, Evidence: []string{"worker.builder-requirement"},
				Confidence: "high", ObservedAt: observedAt,
			})
		}
	}
	return relations
}

func findRuntimePackage(packages []HostRuntimePackage, id string) (HostRuntimePackage, bool) {
	for _, pkg := range packages {
		if pkg.ID == id {
			return pkg, true
		}
	}
	return HostRuntimePackage{}, false
}

// localRuntimePackageRelations records which Manager Packages the local
// Organizer uses. Both endpoints must have been independently observed.
func localRuntimePackageRelations(packages []HostRuntimePackage, observedAt time.Time) []HostRuntimeRelation {
	result := []HostRuntimeRelation{}
	for _, pkg := range packages {
		if pkg.ID == localRuntimePackageID || !packageHasRole(pkg, PackageRoleManager) {
			continue
		}
		result = append(result, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: localRuntimePackageID, To: pkg.ID,
			Kind: packageRelationUses, Evidence: []string{"computer.inventory"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	return result
}

func runtimeIdentifierSegment(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var result strings.Builder
	lastDash := false
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '-' || character == '_' || character == '.' {
			result.WriteRune(character)
			lastDash = character == '-'
		} else if result.Len() > 0 && !lastDash {
			result.WriteByte('-')
			lastDash = true
		}
	}
	segment := strings.Trim(result.String(), "-")
	if segment == "" {
		return "unknown"
	}
	return segment
}
