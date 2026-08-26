package runtime

import (
	"testing"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
)

func TestPackageManagerRouteKeyNormalizesPackageIDsAndAliases(t *testing.T) {
	tests := map[string]string{
		" NPM ":                "npm",
		"PACKAGE:MANAGER/PIP3": "pip",
		"brew":                 "homebrew",
		"apt-get":              "apt",
		"choco":                "chocolatey",
		"port":                 "macports",
	}
	for input, want := range tests {
		if got := packageManagerRouteKey(input); got != want {
			t.Errorf("packageManagerRouteKey(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestConfiguredPackageManagerRouteKeysAreSortedAndCanonical(t *testing.T) {
	manifests := []PluginManifest{
		{Provides: []string{
			installerprotocol.ScopedInstallActionCapability("npm"),
			installerprotocol.ScopedInstallActionCapability("brew"),
		}},
		{Provides: []string{"package.install.action.NPM", "package.install.action.pip3"}},
	}
	got := configuredPackageManagerRouteKeys(manifests)
	want := []string{"homebrew", "npm", "pip"}
	if len(got) != len(want) {
		t.Fatalf("configured route keys = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("configured route keys = %v, want %v", got, want)
		}
	}
}
