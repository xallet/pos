package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingPacketObserverPackage struct {
	id         string
	capability string
	kind       packetprotocol.Kind
}

func (p recordingPacketObserverPackage) ID() string { return p.id }

func (p recordingPacketObserverPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.id, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{string(packageprotocol.RoleOrganizer)}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve}, Provides: []string{p.capability},
	}
}

func (p recordingPacketObserverPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingPacketObserverPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingPacketObserverPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	var request packetprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Observation: &pluginprotocol.Observation{Packets: []packetprotocol.Observation{{
		ID: "packet:" + string(p.kind) + ":" + p.id, Kind: p.kind, Status: "available",
	}}}}, nil
}

func TestSupervisorObservesPacketsThroughSelectedOrganizerPackages(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	providers := []recordingPacketObserverPackage{
		{id: "xallet.io/filesystem-observer", capability: "packet.observe.volume", kind: packetprotocol.KindVolume},
		{id: "xallet.io/network-observer", capability: "packet.observe.network", kind: packetprotocol.KindNetwork},
		{id: displayObserverPackageID, capability: "packet.observe.peripheral", kind: packetprotocol.KindPeripheral},
		{id: "example.io/peripheral-observer", capability: "packet.observe.peripheral", kind: packetprotocol.KindPeripheral},
	}
	manifests := make([]PluginManifest, 0, len(providers))
	for _, provider := range providers {
		supervisor.plugins.Register(provider)
		manifests = append(manifests, PluginManifest{
			ID: provider.id, Name: provider.id, Version: "0.1.0", Protocol: pluginprotocol.Version,
			Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
			Surfaces: []pluginprotocol.Surface{pluginprotocol.SurfaceObservation}, Capabilities: []string{pluginprotocol.CapabilityObserve},
			Provides: []string{provider.capability},
		})
	}
	if err := supervisor.ApplyPluginComposition(context.Background(), manifests); err != nil {
		t.Fatal(err)
	}
	packages, packets, relations, err := supervisor.ObserveComputerPackets(context.Background(), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 4 || len(packets) != 4 || len(relations) != 4 {
		t.Fatalf("unexpected Packet graph: packages=%+v packets=%+v relations=%+v", packages, packets, relations)
	}
	for _, relation := range relations {
		if relation.Kind != packageRelationObserves || relation.ObservedByPackageID != relation.From {
			t.Fatalf("Packet relation lost observer provenance: %+v", relation)
		}
	}
}

func TestComputerPacketRefreshRemovesAbsentObservation(t *testing.T) {
	store, control := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	first := HostRuntimeInventory{
		NodeID: identity.NodeID, ObservedAt: now,
		Packets: []HostRuntimePacket{{ID: "packet:peripheral:display", Kind: packetprotocol.KindPeripheral, Status: "available", ObservedAt: now}},
	}
	if err := control.applyHostRuntimeInventory(first); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{NodeID: identity.NodeID, ObservedAt: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	refreshed, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed.Packets) != 0 || len(refreshed.Computer.Packets) != 0 {
		t.Fatalf("stale Packet survived replacement observation: %+v", refreshed.Packets)
	}
}
