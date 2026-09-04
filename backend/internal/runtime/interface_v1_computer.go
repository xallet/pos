package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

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
			return emptyV1ComputerDetail(monitor), true, nil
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

func emptyV1ComputerDetail(monitor httpinterface.V1ComputerMonitorEntry) V1ComputerDetail {
	return V1ComputerDetail{
		V1ComputerMonitorEntry: monitor,
		Packages:               []V1ComputerPackage{},
		Packets:                emptyV1ComputerPackets(),
		Relations:              []V1SoftwareRelation{},
	}
}

func emptyV1ComputerPackets() V1ComputerPackets {
	empty := func(status string) V1PacketCollection {
		return V1PacketCollection{Status: status, Items: []V1Packet{}}
	}
	return V1ComputerPackets{
		Volumes: empty("not_observed"), Networks: empty("not_observed"), Peripherals: empty("unsupported"),
	}
}

func v1ComputerDetail(entry ComputerMonitorEntry, inventory HostRuntimeInventory) (V1ComputerDetail, error) {
	packages := make([]V1ComputerPackage, 0, len(inventory.Packages))
	packageIndexes := make(map[string]int, len(inventory.Packages))
	relations := make([]V1SoftwareRelation, 0, len(inventory.Relations))
	provides := map[string][]string{}
	for _, relation := range inventory.Relations {
		if relation.Kind == "provides" {
			provides[relation.From] = append(provides[relation.From], relation.To)
		}
		relations = append(relations, V1SoftwareRelation{From: relation.From, To: relation.To, Kind: relation.Kind, Evidence: append([]string(nil), relation.Evidence...), Confidence: relation.Confidence, ObservedByPackageID: relation.ObservedByPackageID, ObservedAt: relation.ObservedAt})
	}
	for _, pkg := range inventory.Packages {
		packageIndexes[pkg.ID] = len(packages)
		packages = append(packages, V1ComputerPackage{V1SoftwarePackage: V1SoftwarePackage{
			ID: pkg.ID, Name: pkg.Name, Roles: packageRoleStrings(pkg.Roles), SourceKind: pkg.SourceKind, Version: pkg.Version,
			InstalledBy: pkg.InstalledBy, RuntimeID: string(pkg.RuntimeID), Capabilities: append([]string(nil), pkg.Capabilities...), Status: pkg.Status,
			Ownership: pkg.Ownership, Provides: append([]string(nil), provides[pkg.ID]...), ObservedByPackageID: pkg.ObservedByPackageID, ObservedAt: pkg.ObservedAt,
		}, Workers: []V1SoftwareWorker{}, Containers: []V1SoftwareContainer{}, Installations: []V1Installation{}})
	}
	for _, installation := range inventory.Installations {
		index, ok := packageIndexes[installation.PackageID]
		if !ok {
			continue
		}
		packages[index].Installations = append(packages[index].Installations, V1Installation{
			ID: installation.ID, Name: installation.Name, Version: installation.Version, Status: installation.Status, PackageID: installation.PackageID,
			Provides: append([]string(nil), provides[installation.ID]...), ObservedByPackageID: installation.ObservedByPackageID, ObservedAt: installation.ObservedAt,
		})
	}
	for _, worker := range inventory.Workers {
		index, ok := packageIndexes[worker.PackageID]
		if !ok {
			continue
		}
		packages[index].Workers = append(packages[index].Workers, V1SoftwareWorker{ID: worker.ID, PackageID: worker.PackageID, BuilderPackageID: worker.BuilderPackageID, ContainerID: worker.ContainerID, ManagerPackageID: worker.ManagerPackageID, Status: worker.Status, Health: worker.Health, Ownership: worker.Ownership, ObservedByPackageID: worker.ObservedByPackageID, ObservedAt: worker.ObservedAt})
	}
	for _, container := range inventory.Containers {
		index, ok := packageIndexes[container.ManagerPackageID]
		if !ok {
			continue
		}
		workerIDs := make([]string, 0)
		for _, worker := range inventory.Workers {
			if worker.ContainerID == container.ID {
				workerIDs = append(workerIDs, worker.ID)
			}
		}
		sort.Strings(workerIDs)
		packages[index].Containers = append(packages[index].Containers, V1SoftwareContainer{ID: container.ID, ManagerPackageID: container.ManagerPackageID, RuntimeID: string(container.RuntimeID), Status: container.Status, Health: container.Health, Ownership: container.Ownership, ObservedByPackageID: container.ObservedByPackageID, ObservedAt: container.ObservedAt, WorkerIDs: workerIDs})
	}
	for index := range packages {
		sort.Slice(packages[index].Installations, func(i, j int) bool { return packages[index].Installations[i].ID < packages[index].Installations[j].ID })
		sort.Slice(packages[index].Workers, func(i, j int) bool { return packages[index].Workers[i].ID < packages[index].Workers[j].ID })
		sort.Slice(packages[index].Containers, func(i, j int) bool { return packages[index].Containers[i].ID < packages[index].Containers[j].ID })
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From != relations[j].From {
			return relations[i].From < relations[j].From
		}
		if relations[i].To != relations[j].To {
			return relations[i].To < relations[j].To
		}
		return relations[i].Kind < relations[j].Kind
	})
	monitor, err := v1ComputerMonitorFromRuntime(entry)
	if err != nil {
		return V1ComputerDetail{}, err
	}
	return V1ComputerDetail{V1ComputerMonitorEntry: monitor, Packages: packages, Packets: v1ComputerPackets(inventory), Relations: relations}, nil
}

func v1ComputerPackets(inventory HostRuntimeInventory) V1ComputerPackets {
	observation := inventory.Computer.OCIResourceObservation
	packets := emptyV1ComputerPackets()
	packets.Volumes.Status = v1PacketObservationStatus(observation.VolumeComplete, observation.ObservedAt)
	packets.Volumes.ManagedCount = inventory.Computer.Health.ManagedVolumeCount
	packets.Volumes.ExternalCount = inventory.Computer.Health.ExternalVolumeCount
	packets.Volumes.ObservedAt = observation.ObservedAt
	packets.Networks.Status = v1PacketObservationStatus(observation.NetworkComplete, inventory.ObservedAt)
	packets.Networks.ManagedCount = inventory.Computer.Health.ManagedNetworkCount
	packets.Networks.ExternalCount = inventory.Computer.Health.ExternalNetworkCount
	packets.Networks.ObservedAt = inventory.ObservedAt
	for _, packet := range inventory.Packets {
		item := V1Packet{
			ID: packet.ID, Kind: string(packet.Kind), Name: packet.Name, Status: packet.Status,
			Capabilities: append([]string(nil), packet.Capabilities...), ObservedByPackageID: packet.ObservedByPackageID,
			ObservedAt: packet.ObservedAt,
		}
		if packet.Volume != nil {
			item.Volume = &V1VolumePacketSummary{Scope: packet.Volume.Scope, CapacityBytes: packet.Volume.CapacityBytes, AvailableBytes: packet.Volume.AvailableBytes, Writable: packet.Volume.Writable}
		}
		if packet.Network != nil {
			item.Network = &V1NetworkPacketSummary{Online: packet.Network.Online, PrivateNetwork: packet.Network.PrivateNetwork, InterfaceCount: packet.Network.InterfaceCount}
		}
		if packet.Peripheral != nil {
			item.Peripheral = &V1PeripheralPacketSummary{Class: packet.Peripheral.Class, Count: packet.Peripheral.Count}
		}
		var collection *V1PacketCollection
		switch item.Kind {
		case "volume":
			collection = &packets.Volumes
		case "network":
			collection = &packets.Networks
		case "peripheral":
			collection = &packets.Peripherals
		default:
			continue
		}
		collection.Items = append(collection.Items, item)
		collection.Status = "complete"
		if packet.ObservedAt.After(collection.ObservedAt) {
			collection.ObservedAt = packet.ObservedAt
		}
	}
	for _, collection := range []*V1PacketCollection{&packets.Volumes, &packets.Networks, &packets.Peripherals} {
		sort.Slice(collection.Items, func(i, j int) bool { return collection.Items[i].ID < collection.Items[j].ID })
	}
	return packets
}

func v1PacketObservationStatus(complete bool, observedAt time.Time) string {
	if complete {
		return "complete"
	}
	if observedAt.IsZero() {
		return "not_observed"
	}
	return "partial"
}
