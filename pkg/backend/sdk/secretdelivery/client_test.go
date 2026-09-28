package secretdelivery

import (
	"testing"

	secretprotocol "github.com/xallet/xallet/protocol/secretdelivery"
)

func TestFromEnvironmentRequiresAllStartupBindings(t *testing.T) {
	t.Setenv(secretprotocol.EndpointEnvironment, "")
	t.Setenv(secretprotocol.SessionEnvironment, "")
	if _, err := FromEnvironment("xallet.io/package"); err == nil {
		t.Fatal("expected missing startup bindings to be rejected")
	}
}
