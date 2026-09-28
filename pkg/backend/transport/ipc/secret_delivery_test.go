package ipc

import (
	"context"
	"testing"

	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

func TestSecretDeliveryIPCReleasesValueOnlyThroughDedicatedTransport(t *testing.T) {
	endpoint := testEndpoint(t)
	server, err := NewSecretDeliveryServer(endpoint, func(_ context.Context, request secretdelivery.Request) secretdelivery.Response {
		if request.PackageID != "xallet.io/package" || request.Session != "session" || request.Handle != "handle" {
			return secretdelivery.ErrorResponse(request, "denied")
		}
		return secretdelivery.NewResponse(request, "not-in-plugin-payload")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	done := make(chan error, 1)
	go func() { done <- server.Serve(context.Background()) }()

	request := secretdelivery.NewRequest("request", "xallet.io/package", "session", "handle")
	response, err := SecretDeliveryCall(context.Background(), endpoint, request)
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.Value != "not-in-plugin-payload" {
		t.Fatalf("unexpected secret delivery response: %+v", response)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
