package runtime

import (
	"context"
	"sort"
	"strings"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/computerprobe"
)

const computerSchema = "xallet.computer.v1"

// probeComputer returns placement-relevant local facts without
// exporting device identifiers, paths, interfaces, addresses, profiles, or
// credentials into Xallet state.
func probeComputer(observedAt time.Time) Computer {
	response, err := computerprobe.New(computerprobe.Config{ObservedAt: func() time.Time { return observedAt }}).Observe(context.Background(), computerprotocol.NewRequest("computer-environment-fallback"))
	if err != nil {
		return Computer{Schema: computerSchema, ObservedAt: observedAt}
	}
	return Computer{
		Schema: response.Schema, Platform: response.Platform, Architecture: response.Architecture,
		Runtime: response.Runtime, CPUCount: response.CPUCount, CPUCapacity: response.CPUCapacity,
		MemoryCapacityBytes: response.MemoryCapacityBytes, Containerized: response.Containerized,
		Network:    ComputerNetwork{InterfaceCount: response.Network.InterfaceCount, Online: response.Network.Online, PrivateNetwork: response.Network.PrivateNetwork},
		ObservedAt: response.ObservedAt,
	}
}

func linuxCPUCapacity(readFile func(string) ([]byte, error), hostCPUCapacity float64) float64 {
	return computerprobe.LinuxCPUCapacity(readFile, hostCPUCapacity)
}

func linuxMemoryCapacityBytes(readFile func(string) ([]byte, error)) uint64 {
	return computerprobe.LinuxMemoryCapacityBytes(readFile)
}

func parseMemoryCapacityBytes(value string, multiplier uint64) uint64 {
	return computerprobe.ParseMemoryCapacityBytes(value, multiplier)
}

// runtimePackagesFromObservation translates a normalized Package observation
// from any selected Package into the kernel's graph type. The observer owns
// Package identity, roles, capabilities, and relationships; the kernel only
// validates and records the neutral observation.
func runtimePackagesFromObservation(observation pluginprotocol.Observation, observedAt time.Time, observedByPackageID string, defaults ...PackageRole) ([]HostRuntimePackage, []HostRuntimeRelation) {
	result := make([]HostRuntimePackage, 0, len(observation.Packages))
	for _, observed := range observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		result = append(result, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: observedPackageRoles(observed.Roles, defaults...), SourceKind: firstNonEmpty(observed.SourceKind, observed.Kind),
			Version:      observed.Version,
			Capabilities: uniqueSortedStrings(observed.Capabilities), Ownership: "observed", Status: observed.Status,
			ObservedByPackageID: observedByPackageID, ObservedAt: observedAt,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	relations := make([]HostRuntimeRelation, 0, len(observation.Relations))
	for _, observed := range observation.Relations {
		if strings.TrimSpace(observed.From) == "" || strings.TrimSpace(observed.To) == "" || strings.TrimSpace(observed.Kind) == "" {
			continue
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: observed.From, To: observed.To,
			Kind: observed.Kind, Evidence: append([]string(nil), observed.Evidence...),
			Confidence: observed.Confidence, ObservedByPackageID: observedByPackageID, ObservedAt: observedAt,
		})
	}
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From == relations[j].From {
			return relations[i].To < relations[j].To
		}
		return relations[i].From < relations[j].From
	})
	return result, relations
}
