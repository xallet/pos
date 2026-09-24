package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	extension "github.com/akive/xallet/backend/protocol/extension"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestInterfaceFacadeDispatchRequiresActiveInterfacePackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	descriptor := pluginprotocol.Descriptor{
		ID: "xallet.io/api-v1", Version: "1.0.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindInterface},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceInterface},
		Capabilities: []string{pluginprotocol.OperationInterfaceHTTP},
	}
	supervisor.plugins.Register(NewProcessPluginWithDescriptor("xallet.io/api-v1", "/bin/true", nil, nil, t.TempDir(), descriptor))
	server.activePluginEntries = []PluginManifest{{
		ID: "xallet.io/api-v1", Version: "1.0.0", Kinds: []pluginprotocol.Kind{pluginprotocol.KindInterface},
	}}

	call := interfaceprotocol.NewFacadeCall("request-one:facade:1", "xallet.io/api-v1", "v1.composition", nil, time.Time{})
	intent, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: call.RequestID,
		Operation: pluginprotocol.OperationInterfaceFacadeCall, Surface: pluginprotocol.SurfaceInterface,
		Plugin: "xallet.io/api-v1", PackageID: "xallet.io/api-v1", Kind: pluginprotocol.KindInterface,
		Intent: intent,
	}
	response := server.handleInterfaceFacadeRequest(context.Background(), request)
	if !response.OK || response.Result == nil {
		t.Fatalf("facade response = %+v", response)
	}
	var facadeResponse interfaceprotocol.FacadeResponse
	if err := json.Unmarshal(response.Result.Payload, &facadeResponse); err != nil {
		t.Fatal(err)
	}
	if err := facadeResponse.Validate(call); err != nil {
		t.Fatal(err)
	}
	if !facadeResponse.OK {
		t.Fatalf("facade call failed: %s", facadeResponse.Error)
	}

	request.Plugin = "xallet.io/foreign"
	request.PackageID = "xallet.io/foreign"
	response = server.handleInterfaceFacadeRequest(context.Background(), request)
	if response.OK {
		t.Fatal("expected inactive Interface Package to be rejected")
	}
}

func TestInterfaceFacadeDispatchAcceptsActiveDeclaredExtension(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	selection := extension.Selection{ImplementationID: "xallet.io/api-v1", ContributionID: "http-routes", ContractVersion: extension.Version, Mode: extension.ModeCompiledIn, Required: true}
	composition := RuntimeComposition{ID: "extension-api", Extensions: []extension.Selection{selection}}
	server.SetRuntimeComposition(composition, nil)
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err != nil {
		t.Fatal(err)
	}
	call := interfaceprotocol.NewFacadeCall("extension-facade:1", "xallet.io/api-v1", "v1.composition", nil, time.Time{})
	intent, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	response := server.handleInterfaceFacadeRequest(context.Background(), pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: call.RequestID,
		Operation: pluginprotocol.OperationInterfaceFacadeCall, Surface: pluginprotocol.SurfaceInterface,
		Plugin: "xallet.io/api-v1", PackageID: "xallet.io/api-v1", Kind: pluginprotocol.KindInterface, Intent: intent,
	})
	if !response.OK || response.Result == nil {
		t.Fatalf("extension facade response = %+v", response)
	}
	var facadeResponse interfaceprotocol.FacadeResponse
	if err := json.Unmarshal(response.Result.Payload, &facadeResponse); err != nil {
		t.Fatal(err)
	}
	if err := facadeResponse.Validate(call); err != nil || !facadeResponse.OK {
		t.Fatalf("extension facade was rejected: %+v, %v", facadeResponse, err)
	}
	call.Method = "v2.composition"
	intent, err = json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	response = server.handleInterfaceFacadeRequest(context.Background(), pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: call.RequestID,
		Operation: pluginprotocol.OperationInterfaceFacadeCall, Surface: pluginprotocol.SurfaceInterface,
		Plugin: "xallet.io/api-v1", PackageID: "xallet.io/api-v1", Kind: pluginprotocol.KindInterface, Intent: intent,
	})
	if response.OK {
		t.Fatal("extension received a facade family it did not declare")
	}
}
