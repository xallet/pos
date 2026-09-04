package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type packetObservationProvider struct {
	capability string
	kind       packetprotocol.Kind
}

var packetObservationProviders = []packetObservationProvider{
	{capability: "packet.observe.volume", kind: packetprotocol.KindVolume},
	{capability: "packet.observe.network", kind: packetprotocol.KindNetwork},
	{capability: "packet.observe.peripheral", kind: packetprotocol.KindPeripheral},
}

type packetObservationPackage struct {
	manifest PluginManifest
	invoker  PluginInvoker
}

// ObserveComputerPackets asks selected Organizer Packages for privacy-safe
// Volume, Network, and Peripheral facts. Each successful observer is itself
// represented as a Package and linked to the Packet it observed.
func (s *Supervisor) ObserveComputerPackets(ctx context.Context, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimePacket, []HostRuntimeRelation, error) {
	if s == nil || s.plugins == nil {
		return nil, nil, nil, fmt.Errorf("Packet observer Package registry is unavailable")
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, nil, nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	packageByID := map[string]HostRuntimePackage{}
	packets := []HostRuntimePacket{}
	relations := []HostRuntimeRelation{}
	var firstErr error
	for _, provider := range packetObservationProviders {
		for _, selected := range s.resolvePacketObservationPackages(provider.capability) {
			manifest, invoker := selected.manifest, selected.invoker
			request := packetprotocol.NewRequest("computer-packet-observation:"+manifest.ID+":"+string(provider.kind)+":"+observedAt.UTC().Format(time.RFC3339Nano), provider.kind)
			intent, marshalErr := json.Marshal(request)
			if marshalErr != nil {
				if firstErr == nil {
					firstErr = marshalErr
				}
				continue
			}
			packageID := manifest.ID
			invocation := PluginInvocation{
				Operation: pluginprotocol.OperationObserve, Kind: pluginprotocol.KindOrganizer,
				PackageID: packageID, NodeID: identity.NodeID,
				Load:   Manifest{ID: request.RequestID, ItemID: packageID},
				Driver: &Driver{Component: firstNonEmpty(manifest.Driver, "packet-observer")}, Intent: intent,
			}
			invocation, invokeErr := admitPackageInvocation(invocation, invoker, packageprotocol.RoleOrganizer)
			if invokeErr != nil {
				if firstErr == nil {
					firstErr = invokeErr
				}
				continue
			}
			result, invokeErr := invoker.Invoke(ctx, invocation)
			if invokeErr != nil {
				if firstErr == nil {
					firstErr = invokeErr
				}
				continue
			}
			if result.Observation == nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("Packet observer %s returned no observation", packageID)
				}
				continue
			}
			packageByID[packageID] = HostRuntimePackage{
				Schema: "xallet.runtime.package.v1", ID: packageID, Name: firstNonEmpty(manifest.Name, packageID),
				Roles: []PackageRole{PackageRoleOrganizer}, SourceKind: "composition",
				Version: manifest.Version, Capabilities: uniqueSortedStrings(append(append([]string(nil), manifest.Capabilities...), manifest.Provides...)),
				Ownership: "managed", Status: "active", ObservedByPackageID: packageID, ObservedAt: observedAt,
			}
			for _, observed := range result.Observation.Packets {
				if validationErr := observed.Validate(); validationErr != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("Packet observer %s returned an invalid observation: %w", packageID, validationErr)
					}
					continue
				}
				if observed.Kind != provider.kind {
					continue
				}
				packetObservedAt := observed.ObservedAt
				if packetObservedAt.IsZero() {
					packetObservedAt = observedAt
				}
				packets = append(packets, HostRuntimePacket{
					Schema: "xallet.runtime.packet.v1", ID: observed.ID, Kind: observed.Kind,
					Name: observed.Name, Status: observed.Status, Capabilities: uniqueSortedStrings(observed.Capabilities),
					Volume: clonePacketVolumeSummary(observed.Volume), Network: clonePacketNetworkSummary(observed.Network),
					Peripheral:          clonePacketPeripheralSummary(observed.Peripheral),
					ObservedByPackageID: packageID, ObservedAt: packetObservedAt,
				})
				relations = append(relations, HostRuntimeRelation{
					Schema: "xallet.runtime.relation.v1", From: packageID, To: observed.ID, Kind: packageRelationObserves,
					Evidence: []string{provider.capability}, Confidence: "observed",
					ObservedByPackageID: packageID, ObservedAt: packetObservedAt,
				})
			}
		}
	}
	if len(packets) == 0 && firstErr != nil {
		return nil, nil, nil, firstErr
	}
	sort.Slice(packets, func(i, j int) bool { return packets[i].ID < packets[j].ID })
	packages := make([]HostRuntimePackage, 0, len(packageByID))
	for _, observedPackage := range packageByID {
		packages = append(packages, observedPackage)
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages, packets, relations, nil
}

func (s *Supervisor) resolvePacketObservationPackages(capability string) []packetObservationPackage {
	if s == nil || s.plugins == nil || strings.TrimSpace(capability) == "" {
		return nil
	}
	s.packageSelectionMu.RLock()
	manifests := pluginManifestMapValues(s.activePluginManifests)
	configured := s.compositionConfigured
	s.packageSelectionMu.RUnlock()
	resolved := []packetObservationPackage{}
	if configured || len(manifests) > 0 {
		for _, manifest := range manifests {
			if !manifestProvides(manifest, capability) || !packageRolePresent(manifest.EffectiveRoles(), PackageRoleOrganizer) {
				continue
			}
			plugin, found := s.plugins.Get(manifest.ID)
			invoker, ok := plugin.(PluginInvoker)
			if found && ok {
				resolved = append(resolved, packetObservationPackage{manifest: clonePluginManifest(manifest), invoker: invoker})
			}
		}
	} else {
		for _, plugin := range s.plugins.List() {
			descriptor := plugin.Descriptor()
			if !containsStringFold(descriptor.Provides, capability) || !packageRolePresent(packageRolesFromStrings(descriptor.Roles), PackageRoleOrganizer) {
				continue
			}
			invoker, ok := plugin.(PluginInvoker)
			if !ok {
				continue
			}
			resolved = append(resolved, packetObservationPackage{manifest: PluginManifest{
				ID: invoker.ID(), Name: invoker.ID(), Version: descriptor.Version, Protocol: descriptor.Protocol,
				Roles: []PackageRole{PackageRoleOrganizer}, Provides: append([]string(nil), descriptor.Provides...),
				Capabilities: append([]string(nil), descriptor.Capabilities...),
			}, invoker: invoker})
		}
	}
	sort.Slice(resolved, func(i, j int) bool { return resolved[i].manifest.ID < resolved[j].manifest.ID })
	return resolved
}
