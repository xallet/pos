package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type packetObservationProvider struct {
	capability string
	kind       packetprotocol.Kind
	defaultID  string
	component  string
}

var packetObservationProviders = []packetObservationProvider{
	{capability: "packet.observe.volume", kind: packetprotocol.KindVolume, defaultID: "xallet.io/filesystem-observer", component: "filesystem-observer"},
	{capability: "packet.observe.network", kind: packetprotocol.KindNetwork, defaultID: "xallet.io/network-observer", component: "network-observer"},
	{capability: "packet.observe.peripheral", kind: packetprotocol.KindPeripheral, defaultID: displayObserverPackageID, component: "display-observer"},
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
	packages := []HostRuntimePackage{}
	packets := []HostRuntimePacket{}
	relations := []HostRuntimeRelation{}
	var firstErr error
	for _, provider := range packetObservationProviders {
		manifest, invoker, found := s.resolveObservedPackage(provider.capability, packageprotocol.RoleOrganizer, provider.defaultID)
		if !found {
			continue
		}
		request := packetprotocol.NewRequest("computer-packet-observation:"+string(provider.kind)+":"+observedAt.UTC().Format(time.RFC3339Nano), provider.kind)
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
			Driver: &Driver{Component: provider.component}, Intent: intent,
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
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: packageID, Name: manifest.Name,
			Roles: []PackageRole{PackageRoleOrganizer}, SourceKind: "composition",
			Version: manifest.Version, Capabilities: uniqueSortedStrings(append(append([]string(nil), manifest.Capabilities...), manifest.Provides...)),
			Ownership: "managed", Status: "active", ObservedByPackageID: packageID, ObservedAt: observedAt,
		})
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
	if len(packets) == 0 && firstErr != nil {
		return nil, nil, nil, firstErr
	}
	sort.Slice(packets, func(i, j int) bool { return packets[i].ID < packets[j].ID })
	return packages, packets, relations, nil
}
