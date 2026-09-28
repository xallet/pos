package softwareprobe

import "testing"

func TestReusableDriverUsesGenericPackageIdentity(t *testing.T) {
	if DefaultPluginID != "xallet.io/package-observer" || DefaultPluginVersion == "" {
		t.Fatalf("unexpected driver identity: %s %s", DefaultPluginID, DefaultPluginVersion)
	}
}
