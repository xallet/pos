package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	interactionprotocol "github.com/akive/xallet/backend/protocol/interaction"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingInteractionEnginePackage struct {
	invocations []PluginInvocation
}

func (p *recordingInteractionEnginePackage) ID() string { return interactionEngineOrganizerPackageID }

func (p *recordingInteractionEnginePackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityRemove},
	}
}

func (p *recordingInteractionEnginePackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingInteractionEnginePackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingInteractionEnginePackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var request interactionprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	value := interactionprotocol.Response{Protocol: interactionprotocol.Version, RequestID: request.RequestID, OK: true}
	if request.Operation == interactionprotocol.OperationConnect {
		value.Instance = &interactionprotocol.Instance{
			APIVersion: interactionprotocol.ProviderAPIVersion, InstanceID: request.Connect.InstanceID,
			Adapter: request.Connect.Engine.Adapter, Status: "connected",
			Health: interactionprotocol.Health{Status: "healthy", ObservedAt: time.Unix(10, 0).UTC()},
		}
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestInteractionEnginePackageAdapterUsesTypedIPCIntent(t *testing.T) {
	plugin := &recordingInteractionEnginePackage{}
	provider := newPackageInteractionEngineProvider(plugin, plugin.ID(), "https://provider.test", "XALLET_DISPLAY_PROVIDER_TOKEN")
	if provider == nil {
		t.Fatal("expected Package-backed interaction provider")
	}
	instance, err := provider.Connect(context.Background(), DisplayEngineConnectRequest{
		InstanceID: "instance-1", Engine: DisplayEngineSpec{Adapter: "browser"},
		Target: DisplayInteractionTarget{Kind: "web"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if instance.InstanceID != "instance-1" || instance.Adapter != "browser" {
		t.Fatalf("unexpected instance: %+v", instance)
	}
	if len(plugin.invocations) != 1 || plugin.invocations[0].Operation != pluginprotocol.OperationApply {
		t.Fatalf("unexpected Package invocations: %+v", plugin.invocations)
	}
	var request interactionprotocol.Request
	if err := json.Unmarshal(plugin.invocations[0].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Protocol != interactionprotocol.Version || request.TokenEnvironment != "XALLET_DISPLAY_PROVIDER_TOKEN" {
		t.Fatalf("unexpected typed interaction request: %+v", request)
	}
}

func TestInteractionEngineFallbackIsDisabledForExplicitComposition(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	supervisor.SetInteractionEnginePackageFallback(false)
	if _, err := supervisor.interactionEngineProvider("https://provider.test", "TOKEN", nil); err == nil {
		t.Fatal("expected missing interaction Organizer Package to block provider traffic")
	}
}
