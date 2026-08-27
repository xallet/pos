package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestConfigurePluginsRunsSharedDriverWithPackageSpecificConfig(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("uses a POSIX shell driver fixture")
	}

	root := t.TempDir()
	driver := filepath.Join(root, "shared-driver.sh")
	script := `#!/bin/sh
request=$(cat)
request_id=$(printf '%s' "$request" | sed -n 's/.*"requestId":"\([^"]*\)".*/\1/p')
case "$request" in
  *'"operation":"handshake"'*)
    printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"plugin\":{\"id\":\"$XALLET_PACKAGE_ID\",\"version\":\"$XALLET_PACKAGE_VERSION\",\"protocol\":\"xallet.plugin.v1\",\"kinds\":[\"package\"],\"surfaces\":[\"observation\"],\"capabilities\":[\"health\"]}}"
    ;;
  *)
    marker=unknown
    case "$XALLET_PACKAGE_CONFIG" in
      *node*) marker=node ;;
      *python*) marker=python ;;
    esac
    printf '%s\n' "{\"protocol\":\"xallet.plugin.v1\",\"requestId\":\"$request_id\",\"ok\":true,\"result\":{\"status\":\"healthy\",\"message\":\"config-$marker\"}}"
    ;;
esac
`
	if err := os.WriteFile(driver, []byte(script), 0o700); err != nil {
		t.Fatalf("write shared driver fixture: %v", err)
	}

	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	manifests := []PluginManifest{
		{
			ID: "xallet.io/node-builder", Version: "0.1.0", Protocol: pluginprotocol.Version,
			Roles: []PackageRole{PackageRoleBuilder}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage},
			Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
			Capabilities: []string{"observe", "health"}, Driver: "xallet.io/toolchain-observer",
			Config: json.RawMessage(`{"candidate":"node"}`), Executable: driver, Transport: "stdio",
		},
		{
			ID: "xallet.io/python-builder", Version: "0.1.0", Protocol: pluginprotocol.Version,
			Roles: []PackageRole{PackageRoleBuilder}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage},
			Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
			Capabilities: []string{"observe", "health"}, Driver: "xallet.io/toolchain-observer",
			Config: json.RawMessage(`{"candidate":"python"}`), Executable: driver, Transport: "stdio",
		},
	}
	if err := supervisor.ConfigurePlugins(ctx, root, manifests); err != nil {
		t.Fatalf("configure shared-driver Packages: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("shutdown shared-driver Packages: %v", err)
		}
	})

	for _, manifest := range manifests {
		plugin, ok := supervisor.plugins.Get(manifest.ID)
		if !ok {
			t.Fatalf("Package %s was not registered", manifest.ID)
		}
		invoker, ok := plugin.(PluginInvoker)
		if !ok {
			t.Fatalf("Package %s does not expose the invocation boundary", manifest.ID)
		}
		result, err := invoker.Invoke(ctx, PluginInvocation{
			Operation: pluginprotocol.OperationHealth, Kind: pluginprotocol.KindPackage,
			PackageID: manifest.ID,
		})
		if err != nil {
			t.Fatalf("invoke %s through shared driver: %v", manifest.ID, err)
		}
		want := "config-node"
		if strings.Contains(manifest.ID, "python") {
			want = "config-python"
		}
		if result.Message != want {
			t.Fatalf("Package %s did not receive its declarative config: message=%q want=%q", manifest.ID, result.Message, want)
		}
	}
}
