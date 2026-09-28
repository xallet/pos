// Package kernel contains the neutral Xallet authority and domain contracts.
// It must not import provider implementations, transports, or persistence.
package kernel

import (
	"fmt"
	"strings"

	"github.com/xallet/xallet/protocol"
	packetprotocol "github.com/xallet/xallet/protocol/packet"
)

type Package struct {
	ID           string          `json:"id"`
	Name         string          `json:"name,omitempty"`
	Version      string          `json:"version,omitempty"`
	Roles        []protocol.Role `json:"roles"`
	Capabilities []string        `json:"capabilities,omitempty"`
	Status       string          `json:"status,omitempty"`
}

type Worker struct {
	ID               string `json:"id"`
	PackageID        string `json:"packageId"`
	BuilderPackageID string `json:"builderPackageId,omitempty"`
	ContainerID      string `json:"containerId,omitempty"`
	ManagerPackageID string `json:"managerPackageId,omitempty"`
	Status           string `json:"status"`
	Health           string `json:"health,omitempty"`
	Ownership        string `json:"ownership"`
}

type Container struct {
	ID               string `json:"id"`
	ManagerPackageID string `json:"managerPackageId"`
	Status           string `json:"status"`
	Health           string `json:"health,omitempty"`
	Ownership        string `json:"ownership"`
}

type Packet struct {
	ID           string              `json:"id"`
	Kind         packetprotocol.Kind `json:"kind"`
	Name         string              `json:"name,omitempty"`
	Status       string              `json:"status"`
	Capabilities []string            `json:"capabilities,omitempty"`
}

type Graph struct {
	Packages      []Package                    `json:"packages"`
	Workers       []Worker                     `json:"workers"`
	Containers    []Container                  `json:"containers"`
	Packets       []Packet                     `json:"packets"`
	Relationships []protocol.GraphRelationship `json:"relationships"`
}

func (graph Graph) Validate() error {
	packages := make(map[string]Package, len(graph.Packages))
	for _, pkg := range graph.Packages {
		if strings.TrimSpace(pkg.ID) == "" {
			return fmt.Errorf("Package graph contains a Package without an id")
		}
		if len(pkg.Roles) == 0 {
			return fmt.Errorf("Package %s must declare at least one role", pkg.ID)
		}
		for _, role := range pkg.Roles {
			if !validRole(role) {
				return fmt.Errorf("Package %s declares unsupported role %q", pkg.ID, role)
			}
		}
		if _, exists := packages[pkg.ID]; exists {
			return fmt.Errorf("Package graph contains duplicate Package %s", pkg.ID)
		}
		packages[pkg.ID] = pkg
	}
	containers := make(map[string]Container, len(graph.Containers))
	for _, container := range graph.Containers {
		if strings.TrimSpace(container.ID) == "" {
			return fmt.Errorf("Package graph contains a Container without an id")
		}
		if _, exists := containers[container.ID]; exists {
			return fmt.Errorf("Package graph contains duplicate Container %s", container.ID)
		}
		manager, exists := packages[container.ManagerPackageID]
		if !exists || !hasRole(manager.Roles, protocol.RoleManager) {
			return fmt.Errorf("Container %s must be created by a Manager Package", container.ID)
		}
		containers[container.ID] = container
	}
	for id := range containers {
		if _, packageFound := packages[id]; packageFound {
			return fmt.Errorf("Package graph identity %s is used by both a Package and a Container", id)
		}
	}
	packets := make(map[string]Packet, len(graph.Packets))
	for _, packet := range graph.Packets {
		if strings.TrimSpace(packet.ID) == "" {
			return fmt.Errorf("Computer graph contains a Packet without an id")
		}
		if !packet.Kind.Valid() {
			return fmt.Errorf("Packet %s has unsupported kind %q", packet.ID, packet.Kind)
		}
		if strings.TrimSpace(packet.Status) == "" {
			return fmt.Errorf("Packet %s must declare a status", packet.ID)
		}
		if _, exists := packets[packet.ID]; exists {
			return fmt.Errorf("Computer graph contains duplicate Packet %s", packet.ID)
		}
		if _, exists := packages[packet.ID]; exists {
			return fmt.Errorf("Computer graph identity %s is used by both a Package and a Packet", packet.ID)
		}
		if _, exists := containers[packet.ID]; exists {
			return fmt.Errorf("Computer graph identity %s is used by both a Container and a Packet", packet.ID)
		}
		packets[packet.ID] = packet
	}
	workers := make(map[string]Worker, len(graph.Workers))
	for _, worker := range graph.Workers {
		if strings.TrimSpace(worker.ID) == "" {
			return fmt.Errorf("Package graph contains a Worker without an id")
		}
		if _, packageFound := packages[worker.ID]; packageFound {
			return fmt.Errorf("Package graph identity %s is used by both a Package and a Worker", worker.ID)
		}
		if _, containerFound := containers[worker.ID]; containerFound {
			return fmt.Errorf("Package graph identity %s is used by both a Container and a Worker", worker.ID)
		}
		if _, packetFound := packets[worker.ID]; packetFound {
			return fmt.Errorf("Computer graph identity %s is used by both a Packet and a Worker", worker.ID)
		}
		if _, exists := workers[worker.ID]; exists {
			return fmt.Errorf("Package graph contains duplicate Worker %s", worker.ID)
		}
		pkg, exists := packages[worker.PackageID]
		if !exists || !hasRole(pkg.Roles, protocol.RoleWorker) {
			return fmt.Errorf("Worker %s must represent a Worker Package", worker.ID)
		}
		if worker.ContainerID != "" {
			if _, exists := containers[worker.ContainerID]; !exists {
				return fmt.Errorf("Worker %s references unknown Container %s", worker.ID, worker.ContainerID)
			}
		}
		if worker.ManagerPackageID != "" {
			manager, exists := packages[worker.ManagerPackageID]
			if !exists || !hasRole(manager.Roles, protocol.RoleManager) {
				return fmt.Errorf("Worker %s must reference a Manager Package when a manager is declared", worker.ID)
			}
		}
		if worker.BuilderPackageID != "" {
			builder, exists := packages[worker.BuilderPackageID]
			if !exists || !hasRole(builder.Roles, protocol.RoleBuilder) {
				return fmt.Errorf("Worker %s must reference a Builder Package when a Builder is declared", worker.ID)
			}
		}
		workers[worker.ID] = worker
	}
	known := func(id string) bool {
		_, packageFound := packages[id]
		_, workerFound := workers[id]
		_, containerFound := containers[id]
		_, packetFound := packets[id]
		return packageFound || workerFound || containerFound || packetFound
	}
	for _, relationship := range graph.Relationships {
		if err := relationship.Validate(); err != nil {
			return err
		}
		if !known(relationship.From) || !known(relationship.To) {
			return fmt.Errorf("relationship %s -> %s points outside the Computer graph", relationship.From, relationship.To)
		}
		switch relationship.Kind {
		case protocol.RelationshipHosts:
			from, fromPackage := packages[relationship.From]
			to, toPackage := packages[relationship.To]
			if !fromPackage || !toPackage {
				return fmt.Errorf("hosts must connect Packages")
			}
			organizerManager := hasRole(from.Roles, protocol.RoleOrganizer) && hasRole(to.Roles, protocol.RoleManager)
			managerBuilder := hasRole(from.Roles, protocol.RoleManager) && hasRole(to.Roles, protocol.RoleBuilder)
			builderWorker := hasRole(from.Roles, protocol.RoleBuilder) && hasRole(to.Roles, protocol.RoleWorker)
			if !organizerManager && !managerBuilder && !builderWorker {
				return fmt.Errorf("hosts must connect an Organizer to a Manager, a Manager to a Builder, or a Builder to a Worker Package")
			}
		case protocol.RelationshipContains:
			if _, fromContainer := containers[relationship.From]; !fromContainer {
				return fmt.Errorf("contains must originate from a Container")
			}
			if _, toWorker := workers[relationship.To]; !toWorker {
				return fmt.Errorf("contains must target a Worker")
			}
		case protocol.RelationshipCreates:
			if _, fromPackage := packages[relationship.From]; !fromPackage {
				return fmt.Errorf("creates must originate from a Package")
			}
			if _, targetContainer := containers[relationship.To]; targetContainer {
				if !hasRole(packages[relationship.From].Roles, protocol.RoleManager) {
					return fmt.Errorf("only a Manager Package can create a Container")
				}
			} else if _, targetWorker := workers[relationship.To]; !targetWorker {
				if _, targetPackage := packages[relationship.To]; !targetPackage {
					return fmt.Errorf("creates must target a Container, Worker, or Package")
				}
			}
		case protocol.RelationshipObserves:
			if _, fromPackage := packages[relationship.From]; !fromPackage {
				return fmt.Errorf("%s must originate from a Package", relationship.Kind)
			}
			if _, targetPacket := packets[relationship.To]; targetPacket && !hasRole(packages[relationship.From].Roles, protocol.RoleOrganizer) {
				return fmt.Errorf("only an Organizer Package can observe a Packet")
			}
		case protocol.RelationshipProvides, protocol.RelationshipRequires:
			if _, fromPackage := packages[relationship.From]; !fromPackage {
				return fmt.Errorf("%s must originate from a Package", relationship.Kind)
			}
		case protocol.RelationshipUses:
			_, fromPackage := packages[relationship.From]
			_, fromWorker := workers[relationship.From]
			_, fromContainer := containers[relationship.From]
			if !fromPackage && !fromWorker && !fromContainer {
				return fmt.Errorf("uses must originate from a Package or Pack")
			}
		}
	}
	return nil
}

func hasRole(roles []protocol.Role, wanted protocol.Role) bool {
	for _, role := range roles {
		if role == wanted {
			return true
		}
	}
	return false
}

func validRole(role protocol.Role) bool {
	switch role {
	case protocol.RoleOrganizer, protocol.RoleManager, protocol.RoleBuilder, protocol.RoleWorker:
		return true
	default:
		return false
	}
}
