package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/akive/xallet/backend/protocol/plugin"
)

type recordingVirtualizerComponent struct {
	deploys int
	removes int
}

func (c *recordingVirtualizerComponent) ID() string { return "cloudflare" }

func (c *recordingVirtualizerComponent) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{ID: c.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindVirtualizer}}
}

func (c *recordingVirtualizerComponent) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	c.deploys++
	return pluginprotocol.Result{Status: "accepted", Message: "external plugin applied"}, nil
}

func (c *recordingVirtualizerComponent) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	c.removes++
	return pluginprotocol.Result{Status: "removed", Message: "external plugin removed"}, nil
}

func TestGenericVirtualizerAdapterUsesPocketCommand(t *testing.T) {
	adapter := GenericVirtualizerAdapter{}
	deploy, err := adapter.DeployCommand(Driver{Command: "npm run deploy"})
	if err != nil || deploy.Binary != "npm" || strings.Join(deploy.Args, " ") != "run deploy" {
		t.Fatalf("unexpected generic deploy command: %+v err=%v", deploy, err)
	}
}

func TestRegistryCloudVirtualizerRunnerSelectsProviderAdapter(t *testing.T) {
	cloudflare := driverForRunner(RegistryRunner{Driver: "deploy-command", Action: "deploy", Provider: "cloudflare", Component: "xallet.io/cloudflare"})
	if cloudflare.Kind != DriverDeployCommand || cloudflare.Provider != "cloudflare" {
		t.Fatalf("unexpected Cloudflare driver: %+v", cloudflare)
	}
	vercel := driverForRunner(RegistryRunner{Driver: "deploy-command", Action: "deploy", Provider: "vercel", Component: "xallet.io/vercel"})
	if vercel.Kind != DriverDeployCommand || vercel.Provider != "vercel" {
		t.Fatalf("unexpected Vercel driver: %+v", vercel)
	}
}

func TestRegistryRunnerDoesNotInferDeploymentFromProviderName(t *testing.T) {
	runner := RegistryRunner{Driver: "cloudflare-worker"}
	if host, ok := hostForRunner("cloudflare", runner); ok {
		t.Fatalf("provider-specific driver unexpectedly created host %q", host)
	}
	if driver := driverForRunner(runner); driver.Kind == DriverDeployCommand {
		t.Fatalf("provider-specific driver unexpectedly became deployment driver: %+v", driver)
	}
}

func TestPocketVirtualizerItemSelectsProviderFromPocketDefinition(t *testing.T) {
	driver := driverForPocketItem(PocketItem{
		Kind:      PocketItemVirtualizer,
		Runner:    "cloudflare",
		Component: "cloudflare",
		Configuration: map[string]any{
			"driver":  "deploy-command",
			"project": "pocket-worker",
		},
	})
	if driver.Kind != DriverDeployCommand || driver.Provider != "cloudflare" || driver.Component != "cloudflare" || driver.Project != "pocket-worker" {
		t.Fatalf("expected Pocket to select Cloudflare provider, got %+v", driver)
	}
}

func TestSupervisorDeploysAndRemovesVirtualizerLoad(t *testing.T) {
	runner := &recordingRunner{}
	load := Manifest{
		ID:        "cloud-load",
		ServiceID: "telegram-webhook-bot",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind: DriverDeployCommand, Provider: "cloudflare", Project: "demo-worker",
					Command: "npm run deploy:cloudflare", RemoveCommand: "npm run remove:cloudflare",
				},
			},
		},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, runner)
	// Native command execution is an explicit development injection. Normal
	// runtime composition selects xallet.io/virtualizer-organizer instead.
	supervisor.SetVirtualizerAdapters(NewVirtualizerAdapterRegistry(GenericVirtualizerAdapter{}))

	state, err := supervisor.Start(context.Background(), load)
	if err != nil || state.Status != StatusRunning {
		t.Fatalf("expected deployed virtualizer to be running, state=%+v err=%v", state, err)
	}
	state, err = supervisor.Stop(context.Background(), load)
	if err != nil || state.Status != StatusStopped {
		t.Fatalf("expected virtualizer removal to stop Load, state=%+v err=%v", state, err)
	}
	calls := runner.callsCopy()
	if len(calls) != 2 || calls[0] != "npm run deploy:cloudflare" || calls[1] != "npm run remove:cloudflare" {
		t.Fatalf("unexpected virtualizer commands: %v", calls)
	}
}

func TestSupervisorDoesNotUseGenericVirtualizerAdapterByDefault(t *testing.T) {
	load := Manifest{
		ID: "cloud-no-package", ServiceID: "worker",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverDeployCommand, Provider: "generic", Command: "npm run deploy",
		}}},
	}
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, runner)
	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusUnsupported {
		t.Fatalf("expected unselected virtualizer Organizer Package to be unavailable, state=%+v err=%v", state, err)
	}
	if len(runner.callsCopy()) != 0 {
		t.Fatalf("generic host adapter ran without explicit injection: %v", runner.callsCopy())
	}
}

func TestProviderWithoutComponentOrExplicitCommandIsUnsupported(t *testing.T) {
	load := Manifest{
		ID: "cloud-missing-component", ServiceID: "worker",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverDeployCommand, Provider: "cloudflare",
		}}},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusUnsupported {
		t.Fatalf("expected missing external provider component to be unsupported, state=%+v err=%v", state, err)
	}
}

func TestSupervisorPrefersConfiguredVirtualizerComponent(t *testing.T) {
	load := Manifest{
		ID: "cloud-component-load", ServiceID: "telegram-webhook-bot",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverDeployCommand, Provider: "cloudflare", Project: "demo-worker",
		}}},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	component := &recordingVirtualizerComponent{}
	supervisor.SetVirtualizerComponent(component)

	state, err := supervisor.Start(context.Background(), load)
	if err != nil || state.Status != StatusRunning || component.deploys != 1 {
		t.Fatalf("expected external component deployment, state=%+v deploys=%d err=%v", state, component.deploys, err)
	}
	state, err = supervisor.Stop(context.Background(), load)
	if err != nil || state.Status != StatusStopped || component.removes != 1 {
		t.Fatalf("expected external component removal, state=%+v removes=%d err=%v", state, component.removes, err)
	}
}

func TestExplicitCompositionDoesNotRediscoverRemovedVirtualizerComponent(t *testing.T) {
	load := Manifest{
		ID: "removed-component-load", ServiceID: "telegram-webhook-bot",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverDeployCommand, Provider: "cloudflare", Project: "demo-worker",
		}}},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &recordingRunner{})
	component := &recordingVirtualizerComponent{}
	supervisor.SetVirtualizerComponent(component)
	supervisor.activePluginManifests = map[string]PluginManifest{}
	supervisor.SetCompositionConfigured(true)
	supervisor.SetVirtualizerPackageFallback(false)

	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusUnsupported {
		t.Fatalf("removed virtualizer component was rediscovered: state=%+v err=%v", state, err)
	}
	if component.deploys != 0 {
		t.Fatalf("removed virtualizer component was invoked %d time(s)", component.deploys)
	}
}
