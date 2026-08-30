package runtime

import (
	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

// kernelGraphFromInventory projects the runtime observation DTOs into the
// neutral Package/Worker/Container/Packet graph. The runtime still owns observation
// nodes that have not been extracted into kernel contracts, such as installed
// package observations and guest Computer records; those edges are therefore
// intentionally left in the runtime graph and are validated there.
func kernelGraphFromInventory(inventory HostRuntimeInventory) packagekernel.Graph {
	graph := packagekernel.Graph{
		Packages:      make([]packagekernel.Package, 0, len(inventory.Packages)),
		Workers:       make([]packagekernel.Worker, 0, len(inventory.Workers)),
		Containers:    make([]packagekernel.Container, 0, len(inventory.Containers)),
		Packets:       make([]packagekernel.Packet, 0, len(inventory.Packets)),
		Relationships: make([]packageprotocol.GraphRelationship, 0, len(inventory.Relations)),
	}

	for _, observed := range inventory.Packages {
		roles := make([]packageprotocol.Role, 0, len(observed.Roles))
		for _, role := range observed.Roles {
			roles = append(roles, packageprotocol.Role(role))
		}
		graph.Packages = append(graph.Packages, packagekernel.Package{
			ID:           observed.ID,
			Name:         observed.Name,
			Version:      observed.Version,
			Roles:        roles,
			Capabilities: append([]string(nil), observed.Capabilities...),
			Status:       observed.Status,
		})
	}
	for _, observed := range inventory.Workers {
		graph.Workers = append(graph.Workers, packagekernel.Worker{
			ID:               observed.ID,
			PackageID:        observed.PackageID,
			BuilderPackageID: observed.BuilderPackageID,
			ContainerID:      observed.ContainerID,
			ManagerPackageID: observed.ManagerPackageID,
			Status:           observed.Status,
			Health:           observed.Health,
			Ownership:        observed.Ownership,
		})
	}
	for _, observed := range inventory.Containers {
		graph.Containers = append(graph.Containers, packagekernel.Container{
			ID:               observed.ID,
			ManagerPackageID: observed.ManagerPackageID,
			Status:           observed.Status,
			Health:           observed.Health,
			Ownership:        observed.Ownership,
		})
	}
	for _, observed := range inventory.Packets {
		graph.Packets = append(graph.Packets, packagekernel.Packet{
			ID: observed.ID, Kind: observed.Kind, Name: observed.Name, Status: observed.Status,
			Capabilities: append([]string(nil), observed.Capabilities...),
		})
	}

	known := make(map[string]struct{}, len(graph.Packages)+len(graph.Workers)+len(graph.Containers)+len(graph.Packets))
	for _, observed := range graph.Packages {
		known[observed.ID] = struct{}{}
	}
	for _, observed := range graph.Workers {
		known[observed.ID] = struct{}{}
	}
	for _, observed := range graph.Containers {
		known[observed.ID] = struct{}{}
	}
	for _, observed := range graph.Packets {
		known[observed.ID] = struct{}{}
	}
	for _, observed := range inventory.Relations {
		if _, ok := known[observed.From]; !ok {
			continue
		}
		if _, ok := known[observed.To]; !ok {
			continue
		}
		graph.Relationships = append(graph.Relationships, packageprotocol.GraphRelationship{
			From: observed.From,
			To:   observed.To,
			Kind: packageprotocol.PackageRelationshipKind(observed.Kind),
		})
	}
	return graph
}

func validateKernelComputerGraph(inventory HostRuntimeInventory) error {
	if err := kernelGraphFromInventory(inventory).Validate(); err != nil {
		return err
	}
	return nil
}
