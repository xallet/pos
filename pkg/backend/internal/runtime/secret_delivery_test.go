package runtime

import (
	"context"
	"encoding/json"
	"os"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
	secretdeliveryclient "github.com/xallet/xallet/sdk/secretdelivery"
)

func TestRuntimeSecretDeliveryScopesAndConsumesEachHandle(t *testing.T) {
	broker := newRuntimeSecretDeliveryBroker()
	sessionA, err := broker.RegisterPackage("xallet.io/package-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.RegisterPackage("xallet.io/package-b"); err != nil {
		t.Fatal(err)
	}
	references, err := broker.IssueEnvironment("xallet.io/package-a", map[string]string{"API_TOKEN": "must-not-cross-plugin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(references) != 1 {
		t.Fatalf("references = %#v", references)
	}
	payload, err := json.Marshal(references[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "must-not-cross-plugin") {
		t.Fatal("secret value leaked into opaque reference")
	}

	request := secretdelivery.NewRequest("delivery", "xallet.io/package-a", sessionA, references[0].Handle)
	response := broker.Resolve(context.Background(), request)
	if !response.OK || response.Value != "must-not-cross-plugin" {
		t.Fatalf("delivery response = %#v", response)
	}
	if second := broker.Resolve(context.Background(), request); second.OK {
		t.Fatalf("consumed handle remained usable: %#v", second)
	}
}

func TestRuntimeSecretDeliveryRejectsAnotherPackageSession(t *testing.T) {
	broker := newRuntimeSecretDeliveryBroker()
	sessionA, err := broker.RegisterPackage("xallet.io/package-a")
	if err != nil {
		t.Fatal(err)
	}
	sessionB, err := broker.RegisterPackage("xallet.io/package-b")
	if err != nil {
		t.Fatal(err)
	}
	references, err := broker.IssueEnvironment("xallet.io/package-a", map[string]string{"API_TOKEN": "value"})
	if err != nil {
		t.Fatal(err)
	}
	wrongPackage := secretdelivery.NewRequest("delivery", "xallet.io/package-b", sessionB, references[0].Handle)
	if response := broker.Resolve(context.Background(), wrongPackage); response.OK {
		t.Fatalf("another Package received the secret: %#v", response)
	}
	rightPackage := secretdelivery.NewRequest("delivery", "xallet.io/package-a", sessionA, references[0].Handle)
	if response := broker.Resolve(context.Background(), rightPackage); !response.OK || response.Value != "value" {
		t.Fatalf("intended Package could not resolve secret: %#v", response)
	}
}

func TestRuntimeSecretDeliveryExpiresOutstandingHandle(t *testing.T) {
	now := time.Date(2026, time.September, 9, 12, 0, 0, 0, time.UTC)
	broker := newRuntimeSecretDeliveryBroker()
	broker.now = func() time.Time { return now }
	session, err := broker.RegisterPackage("xallet.io/package")
	if err != nil {
		t.Fatal(err)
	}
	references, err := broker.IssueEnvironment("xallet.io/package", map[string]string{"API_TOKEN": "value"})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(runtimeSecretDeliveryTTL + time.Second)
	request := secretdelivery.NewRequest("delivery", "xallet.io/package", session, references[0].Handle)
	if response := broker.Resolve(context.Background(), request); response.OK {
		t.Fatalf("expired handle resolved: %#v", response)
	}
}

func TestSecretDeliveryFacadeServesOneTimePackageScopedReference(t *testing.T) {
	root := packageIPCWorkspaceForTest(t)
	supervisor := NewSupervisor(root, HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := supervisor.StartSecretDeliveryFacade(ctx); err != nil {
		t.Fatalf("start secret delivery facade: %v", err)
	}
	endpoint, err := packageIPCEndpoint(root, secretDeliveryFacadeID)
	if err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" {
		if _, err := os.Stat(endpoint); err != nil {
			t.Fatalf("secret delivery facade did not create private endpoint: %v", err)
		}
	}
	session, err := supervisor.secretDelivery.RegisterPackage("xallet.io/package")
	if err != nil {
		t.Fatal(err)
	}
	references, err := supervisor.secretDelivery.IssueEnvironment("xallet.io/package", map[string]string{"API_TOKEN": "not-in-plugin-payload"})
	if err != nil {
		t.Fatal(err)
	}
	client := &secretdeliveryclient.Client{Endpoint: endpoint, PackageID: "xallet.io/package", Session: session}
	value, err := client.Resolve(ctx, references[0])
	if err != nil || value != "not-in-plugin-payload" {
		t.Fatalf("dedicated facade did not resolve selected Package secret: value=%q err=%v", value, err)
	}
	if _, err := client.Resolve(ctx, references[0]); err == nil {
		t.Fatal("one-time secret delivery handle remained usable")
	}
	if err := supervisor.StopSecretDeliveryFacade(ctx); err != nil {
		t.Fatalf("stop secret delivery facade: %v", err)
	}
	if goruntime.GOOS != "windows" {
		if _, err := os.Stat(endpoint); !os.IsNotExist(err) {
			t.Fatalf("secret delivery endpoint survived shutdown: %v", err)
		}
	}
}
