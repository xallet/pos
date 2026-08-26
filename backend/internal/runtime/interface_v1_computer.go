package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Computers exposes the compact Computer monitor projection to the HTTP
// Interface Package. Runtime inventory remains behind the control-plane
// boundary.
func (f serverInterfaceFacade) V1Computers() ([]httpinterface.V1ComputerMonitorEntry, error) {
	control, ok := f.server.routing()
	if !ok {
		return nil, errors.New("xallet control plane is unavailable")
	}
	entries, err := control.ListComputerMonitorEntries()
	if err != nil {
		return nil, err
	}
	result := make([]httpinterface.V1ComputerMonitorEntry, 0, len(entries))
	for _, entry := range entries {
		projection, err := v1ComputerMonitorFromRuntime(entry)
		if err != nil {
			return nil, err
		}
		result = append(result, projection)
	}
	return result, nil
}

func (f serverInterfaceFacade) V1Computer(id string) (httpinterface.V1ComputerDetail, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1ComputerDetail{}, false, errors.New("xallet control plane is unavailable")
	}
	entries, err := control.ListComputerMonitorEntries()
	if err != nil {
		return httpinterface.V1ComputerDetail{}, false, err
	}
	for _, entry := range entries {
		if entry.NodeID != id {
			continue
		}
		inventory, inventoryErr := control.GetHostRuntimeInventory(entry.NodeID)
		if inventoryErr != nil {
			monitor, monitorErr := v1ComputerMonitorFromRuntime(entry)
			if monitorErr != nil {
				return httpinterface.V1ComputerDetail{}, false, monitorErr
			}
			return httpinterface.V1ComputerDetail{
				V1ComputerMonitorEntry: monitor,
				Software:               emptyV1ComputerSoftware(),
			}, true, nil
		}
		value, detailErr := v1ComputerDetail(entry, inventory)
		if detailErr != nil {
			return httpinterface.V1ComputerDetail{}, false, detailErr
		}
		return value, true, nil
	}
	return httpinterface.V1ComputerDetail{}, false, nil
}

// V1ComputerAction starts an explicit local Computer inventory refresh. The
// refresh remains runtime-owned because it invokes the selected observation
// Packages and persists their normalized output through the kernel.
func (f serverInterfaceFacade) V1ComputerAction(id string, input httpinterface.V1ActionInput) (httpinterface.V1Operation, error) {
	if input.Action != "refresh" {
		return httpinterface.V1Operation{}, errors.New("computer actions are refresh")
	}
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Operation{}, errors.New("xallet control plane is unavailable")
	}
	identity, err := f.server.store.LocalIdentity()
	if err != nil || identity.NodeID != id {
		return httpinterface.V1Operation{}, errors.New("only the local Computer can refresh itself")
	}
	op, err := control.CreateOperation("computer.refresh", "computer:"+id)
	if err != nil {
		return httpinterface.V1Operation{}, err
	}
	go func() {
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "refreshing Computer inventory", nil)
		err := f.server.publishRuntimeInventory(context.Background(), f.server.supervisor.ProbeEngineInventory(context.Background()))
		if err != nil {
			_, _ = control.UpdateOperation(op.ID, OperationFailed, err.Error(), nil)
			return
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "Computer inventory refreshed", nil)
	}()
	return v1OperationFromRuntime(op), nil
}

func v1ComputerMonitorFromRuntime(value ComputerMonitorEntry) (httpinterface.V1ComputerMonitorEntry, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return httpinterface.V1ComputerMonitorEntry{}, err
	}
	var result httpinterface.V1ComputerMonitorEntry
	if err := json.Unmarshal(body, &result); err != nil {
		return httpinterface.V1ComputerMonitorEntry{}, err
	}
	return result, nil
}

func emptyV1ComputerSoftware() V1ComputerSoftware {
	return V1ComputerSoftware{
		Packages: []V1SoftwarePackage{}, Workers: []V1SoftwareWorker{}, Containers: []V1SoftwareContainer{},
		Installations: []V1Installation{}, Relations: []V1SoftwareRelation{},
	}
}

func v1ComputerDetail(entry ComputerMonitorEntry, inventory HostRuntimeInventory) (V1ComputerDetail, error) {
	software := V1ComputerSoftware{
		Packages:      make([]V1SoftwarePackage, 0, len(inventory.Packages)),
		Workers:       make([]V1SoftwareWorker, 0, len(inventory.Workers)),
		Containers:    make([]V1SoftwareContainer, 0, len(inventory.Containers)),
		Installations: make([]V1Installation, 0, len(inventory.Installations)),
		Relations:     make([]V1SoftwareRelation, 0, len(inventory.Relations)),
	}
	provides := map[string][]string{}
	for _, relation := range inventory.Relations {
		if relation.Kind == "provides" {
			provides[relation.From] = append(provides[relation.From], relation.To)
		}
	}
	for _, pkg := range inventory.Installations {
		software.Installations = append(software.Installations, V1Installation{
			ID: pkg.ID, Name: pkg.Name, Version: pkg.Version, Status: pkg.Status, PackageID: pkg.PackageID,
			Provides: append([]string(nil), provides[pkg.ID]...), ObservedByPackageID: pkg.ObservedByPackageID, ObservedAt: pkg.ObservedAt,
		})
	}
	for _, pkg := range inventory.Packages {
		software.Packages = append(software.Packages, V1SoftwarePackage{
			ID: pkg.ID, Name: pkg.Name, Roles: packageRoleStrings(pkg.Roles), SourceKind: pkg.SourceKind, Version: pkg.Version,
			InstalledBy: pkg.InstalledBy, RuntimeID: string(pkg.RuntimeID), Capabilities: append([]string(nil), pkg.Capabilities...), Status: pkg.Status,
			Ownership: pkg.Ownership, Provides: append([]string(nil), provides[pkg.ID]...), ObservedByPackageID: pkg.ObservedByPackageID, ObservedAt: pkg.ObservedAt,
		})
	}
	for _, worker := range inventory.Workers {
		software.Workers = append(software.Workers, V1SoftwareWorker{ID: worker.ID, PackageID: worker.PackageID, BuilderPackageID: worker.BuilderPackageID, ContainerID: worker.ContainerID, ManagerPackageID: worker.ManagerPackageID, Status: worker.Status, Health: worker.Health, Ownership: worker.Ownership, ObservedByPackageID: worker.ObservedByPackageID, ObservedAt: worker.ObservedAt})
	}
	for _, container := range inventory.Containers {
		software.Containers = append(software.Containers, V1SoftwareContainer{ID: container.ID, ManagerPackageID: container.ManagerPackageID, RuntimeID: string(container.RuntimeID), Status: container.Status, Health: container.Health, Ownership: container.Ownership, ObservedByPackageID: container.ObservedByPackageID, ObservedAt: container.ObservedAt})
	}
	for _, relation := range inventory.Relations {
		software.Relations = append(software.Relations, V1SoftwareRelation{From: relation.From, To: relation.To, Kind: relation.Kind, Evidence: append([]string(nil), relation.Evidence...), Confidence: relation.Confidence, ObservedByPackageID: relation.ObservedByPackageID, ObservedAt: relation.ObservedAt})
	}
	sort.Slice(software.Installations, func(i, j int) bool { return software.Installations[i].ID < software.Installations[j].ID })
	sort.Slice(software.Packages, func(i, j int) bool { return software.Packages[i].ID < software.Packages[j].ID })
	sort.Slice(software.Workers, func(i, j int) bool { return software.Workers[i].ID < software.Workers[j].ID })
	sort.Slice(software.Containers, func(i, j int) bool { return software.Containers[i].ID < software.Containers[j].ID })
	sort.Slice(software.Relations, func(i, j int) bool {
		if software.Relations[i].From != software.Relations[j].From {
			return software.Relations[i].From < software.Relations[j].From
		}
		if software.Relations[i].To != software.Relations[j].To {
			return software.Relations[i].To < software.Relations[j].To
		}
		return software.Relations[i].Kind < software.Relations[j].Kind
	})
	monitor, err := v1ComputerMonitorFromRuntime(entry)
	if err != nil {
		return V1ComputerDetail{}, err
	}
	return V1ComputerDetail{V1ComputerMonitorEntry: monitor, Software: software}, nil
}
