package process

import (
	"context"
	"fmt"
	"os"
	"testing"

	host "github.com/akive/xallet/backend/extensions/host"
	extension "github.com/akive/xallet/backend/protocol/extension"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func TestHelperExtensionProcess(t *testing.T) {
	if os.Getenv("XALLET_EXTENSION_HELPER") != "1" {
		return
	}
	endpoint := os.Getenv("XALLET_EXTENSION_IPC_ENDPOINT")
	server, err := transportipc.NewExtensionServer(endpoint, func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
		if request.Operation == extension.IPCHandshake {
			return extension.IPCResponse{OK: true, Descriptor: processTestDescriptor()}
		}
		return extension.IPCResponse{OK: true}
	})
	if err != nil {
		os.Exit(2)
	}
	defer server.Close()
	if err := server.Serve(context.Background()); err != nil {
		os.Exit(3)
	}
}

func TestHelperExtensionStdio(t *testing.T) {
	if os.Getenv("XALLET_EXTENSION_STDIO_HELPER") != "1" {
		return
	}
	err := transportipc.ServeExtensionStdio(context.Background(), os.Stdin, os.Stdout, func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
		if request.Operation == extension.IPCHandshake {
			return extension.IPCResponse{OK: true, Descriptor: processStdioTestDescriptor()}
		}
		return extension.IPCResponse{OK: true}
	})
	if err != nil {
		os.Exit(2)
	}
}

func processTestDescriptor() extension.Descriptor {
	return extension.Descriptor{Protocol: extension.Version, ID: "example.extension", Version: "1.0.0", Modes: []extension.Mode{extension.ModeProcessIPC}, Contributions: []extension.Contribution{{ID: "test", Point: extension.PointAPIInterface, ContractVersion: extension.Version}}}
}

func processStdioTestDescriptor() extension.Descriptor {
	return extension.Descriptor{Protocol: extension.Version, ID: "example.stdio-extension", Version: "1.0.0", Modes: []extension.Mode{extension.ModeProcessStdio}, Contributions: []extension.Contribution{{ID: "test", Point: extension.PointAPIInterface, ContractVersion: extension.Version}}}
}

func TestFactoryStartsHandshakesAndStopsExternalExtension(t *testing.T) {
	endpoint := fmt.Sprintf("/tmp/xallet-extension-process-%d.sock", os.Getpid())
	factory, err := New(processTestDescriptor(), os.Args[0], []string{"-test.run=TestHelperExtensionProcess"}, endpoint, map[string]string{"XALLET_EXTENSION_HELPER": "1"})
	if err != nil {
		t.Fatal(err)
	}
	activated, err := factory.Activate(context.Background(), host.Instance{ID: "extension-1", Selection: extension.Selection{ImplementationID: "example.extension", ContributionID: "test", ContractVersion: extension.Version, Mode: extension.ModeProcessIPC, Required: true}})
	if err != nil {
		t.Fatal(err)
	}
	runtime, ok := activated.(*Runtime)
	if !ok {
		t.Fatalf("activated runtime type = %T", activated)
	}
	if err := runtime.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Invoke(context.Background(), extension.Invocation{
		Protocol: extension.Version, InstanceID: "extension-1", Generation: 1,
		ContributionID: "test", RequestID: "after-drain", Operation: "test",
	}); err == nil {
		t.Fatal("draining extension accepted a new invocation")
	}
	if err := runtime.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStdioFactoryStartsHandshakesAndStopsExternalExtension(t *testing.T) {
	factory, err := NewStdio(processStdioTestDescriptor(), os.Args[0], []string{"-test.run=TestHelperExtensionStdio"}, map[string]string{"XALLET_EXTENSION_STDIO_HELPER": "1"})
	if err != nil {
		t.Fatal(err)
	}
	activated, err := factory.Activate(context.Background(), host.Instance{ID: "extension-stdio-1", Generation: 1, Selection: extension.Selection{ImplementationID: "example.stdio-extension", ContributionID: "test", ContractVersion: extension.Version, Mode: extension.ModeProcessStdio, Required: true}})
	if err != nil {
		t.Fatal(err)
	}
	runtime, ok := activated.(*StdioRuntime)
	if !ok {
		t.Fatalf("activated runtime type = %T", activated)
	}
	if err := runtime.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Invoke(context.Background(), extension.Invocation{
		Protocol: extension.Version, InstanceID: "extension-stdio-1", Generation: 1,
		ContributionID: "test", RequestID: "after-drain", Operation: "test",
	}); err == nil {
		t.Fatal("draining stdio extension accepted a new invocation")
	}
	if err := runtime.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeAcceptsSelectedBindingClaimNotRegistryOnlyFields(t *testing.T) {
	expected := processTestDescriptor()
	expected.Modes = []extension.Mode{extension.ModeCompiledIn, extension.ModeProcessIPC}
	expected.Platforms = []string{"darwin", "linux", "windows"}
	actual := processTestDescriptor()
	selection := extension.Selection{ImplementationID: expected.ID, ContributionID: "test", ContractVersion: extension.Version, Mode: extension.ModeProcessIPC, Required: true}
	if !matchesSelectedDescriptor(actual, expected, selection) {
		t.Fatal("selected process binding was rejected because it omitted registry-only modes/platforms")
	}
	actual.Contributions[0].HostOperations = []string{"different"}
	expected.Contributions[0].HostOperations = []string{"expected"}
	if matchesSelectedDescriptor(actual, expected, selection) {
		t.Fatal("process handshake accepted a mismatched selected contribution")
	}
}
