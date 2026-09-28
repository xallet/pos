package installer

import "testing"

func TestScopedInstallActionCapabilityNormalizesManagerID(t *testing.T) {
	if got := ScopedInstallActionCapability(" NPM "); got != "package.install.action.npm" {
		t.Fatalf("scoped install capability = %q", got)
	}
}
