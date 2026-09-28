package networktarget

import "testing"

func TestConnectIntentUsesOnlyTheBoundedDestination(t *testing.T) {
	intent, err := ConnectIntent("https://example.test:9443/private/path?ignored=value")
	if err != nil {
		t.Fatal(err)
	}
	if intent.Operation != "connect" || intent.Protocol != "https" || intent.Host != "example.test" || intent.Port != 9443 {
		t.Fatalf("unexpected intent: %+v", intent)
	}
}

func TestConnectIntentRejectsUnsafeOrIncompleteURLs(t *testing.T) {
	for _, rawURL := range []string{
		"", "example.test", "ftp://example.test", "https://user:secret@example.test", "https://example.test:70000",
	} {
		if _, err := ConnectIntent(rawURL); err == nil {
			t.Fatalf("expected %q to be rejected", rawURL)
		}
	}
}

func TestTCPConnectIntentUsesExactHostAndPort(t *testing.T) {
	intent, err := TCPConnectIntent("[::1]:9443")
	if err != nil {
		t.Fatal(err)
	}
	if intent.Operation != "connect" || intent.Protocol != "tcp" || intent.Host != "::1" || intent.Port != 9443 {
		t.Fatalf("unexpected TCP intent: %+v", intent)
	}
}

func TestLoopbackTCPConnectIntentRejectsRemoteOrAmbiguousTargets(t *testing.T) {
	if _, err := LoopbackTCPConnectIntent("127.0.0.1:9000"); err != nil {
		t.Fatalf("loopback target was rejected: %v", err)
	}
	for _, address := range []string{"localhost:9000", "example.test:9000", "127.0.0.1:0", "127.0.0.1:9000/path"} {
		if _, err := LoopbackTCPConnectIntent(address); err == nil {
			t.Fatalf("unsafe TCP target %q was accepted", address)
		}
	}
}
