package runtime

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestRegistryTrustVerifiesSignedTrustedPackageDuringCompositionLoad(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest := trustedTestPluginManifest()
	signature, err := SignPluginManifest(manifest, "team-key", privateKey)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Signature = &signature
	keys, err := json.Marshal(map[string]string{
		"team-key": base64.RawStdEncoding.EncodeToString(publicKey),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XALLET_REGISTRY_REQUIRE_SIGNATURES", "true")
	t.Setenv("XALLET_REGISTRY_TRUST_KEYS", string(keys))

	catalog, err := NewCatalogFromSource(context.Background(), BundleRegistrySource{
		Entries: []RegistryManifest{testRegistryManifest("signed-package-service")},
		Plugins: []PluginManifest{manifest},
	})
	if err != nil {
		t.Fatalf("load signed registry: %v", err)
	}
	selected, err := catalog.PluginEntriesForComposition(RuntimeComposition{
		Configured: true,
		Packages:   []CompositionPackageReference{{ID: manifest.ID}},
	})
	if err != nil || len(selected) != 1 || !selected[0].SignatureVerified {
		t.Fatalf("expected verified trusted Package selection: selected=%+v err=%v", selected, err)
	}
}

func TestRegistryTrustRejectsUnsignedTrustedPackage(t *testing.T) {
	policy := RegistryTrustPolicy{RequireTrustedSignatures: true}
	manifest := trustedTestPluginManifest()
	if err := policy.VerifyPluginManifest(&manifest); err == nil || !strings.Contains(err.Error(), "has no registry signature") {
		t.Fatalf("expected unsigned trusted Package rejection, got %v", err)
	}
}

func TestRegistryTrustRejectsTamperedManifest(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest := trustedTestPluginManifest()
	signature, err := SignPluginManifest(manifest, "team-key", privateKey)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Signature = &signature
	manifest.Capabilities = append(manifest.Capabilities, "tampered")
	policy := RegistryTrustPolicy{TrustedKeys: map[string]ed25519.PublicKey{"team-key": publicKey}}
	if err := policy.VerifyPluginManifest(&manifest); err == nil || !strings.Contains(err.Error(), "signature is invalid") {
		t.Fatalf("expected tampered Package rejection, got %v", err)
	}
}

func TestRegistryTrustAllowsUnsignedLocalDevelopmentPackage(t *testing.T) {
	manifest := trustedTestPluginManifest()
	manifest.Trust = PackageTrustLocal
	if err := (RegistryTrustPolicy{RequireTrustedSignatures: true}).VerifyPluginManifest(&manifest); err != nil {
		t.Fatalf("unsigned local Package should remain available in development: %v", err)
	}
}

func trustedTestPluginManifest() PluginManifest {
	return PluginManifest{
		ID: "xallet.io/signed-test", Version: "1.0.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Capabilities: []string{pluginprotocol.CapabilityApply}, Trust: PackageTrustTrusted,
	}
}
