package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func selectionInterface(id, prefix string) PluginManifest {
	config, _ := json.Marshal(map[string]string{"prefix": prefix})
	return PluginManifest{ID: id, Version: "1.0.0", Protocol: pluginprotocol.Version,
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindInterface}, Driver: "test", Config: config,
		Capabilities: []string{pluginprotocol.CapabilityInterfaceHTTP}}
}

func TestInterfaceSelectionRejectsUnsafePrefixes(t *testing.T) {
	for _, prefix := range []string{"", "/", "/test//nested", "/test/../v1", "/test/{id}", "/test%2fv1", "/test?query", "/test\\path", "/test path", "/healthz", "/.well-known/xallet-node/nested", "/api", "/api/custom", peerGatewayBasePath, snapshotHandoffBasePath, peerPairingClaimPath, guestInventoryBasePath, linkCommandBasePath} {
		t.Run(prefix, func(t *testing.T) {
			if err := validateInterfaceSelection([]PluginManifest{selectionInterface("test", prefix)}); err == nil {
				t.Fatalf("accepted prefix %q", prefix)
			}
		})
	}
}

func TestInterfaceSelectionAllowsDistinctAndNonHTTPInterfaces(t *testing.T) {
	nonHTTP := selectionInterface("acp", "/unused")
	nonHTTP.Config = json.RawMessage(`{"transport":"stdio"}`)
	if err := validateInterfaceSelection([]PluginManifest{selectionInterface("v1", "/v1"), selectionInterface("custom", "/custom/"), nonHTTP}); err != nil {
		t.Fatal(err)
	}
}

func TestInterfaceConflictRejectedBeforeActivation(t *testing.T) {
	manifests := []PluginManifest{selectionInterface("first", "/custom"), selectionInterface("second", "/custom/")}
	catalog := NewCatalog(nil)
	catalog.pluginEntries = manifests
	if _, err := catalog.PluginEntriesForComposition(RuntimeComposition{}); err == nil || !strings.Contains(err.Error(), "same HTTP prefix") {
		t.Fatalf("catalog accepted conflict: %v", err)
	}
	// No root or executable is supplied: route validation must fail before
	// artifact resolution, installation, or lifecycle mutation can occur.
	supervisor := &Supervisor{plugins: NewPluginRegistry()}
	if err := supervisor.ApplyPluginComposition(context.Background(), manifests); err == nil || !strings.Contains(err.Error(), "same HTTP prefix") {
		t.Fatalf("activation accepted conflict: %v", err)
	}
}
