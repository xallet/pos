package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	extension "github.com/akive/xallet/backend/protocol/extension"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func TestExternalV1PackageCallsHostFacade(t *testing.T) {
	endpoint := fmt.Sprintf("/tmp/xallet-api-facade-%d.sock", os.Getpid())
	host, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		if request.Operation != pluginprotocol.OperationInterfaceFacadeCall {
			return pluginprotocol.ErrorResponse(request, fmt.Errorf("unexpected operation %q", request.Operation))
		}
		var call interfaceprotocol.FacadeCall
		if err := json.Unmarshal(request.Intent, &call); err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		if call.Method != "v1.status" {
			return pluginprotocol.ErrorResponse(request, fmt.Errorf("unexpected facade method %q", call.Method))
		}
		payload, _ := json.Marshal(httpinterface.V1Status{Ownership: "unowned", Mode: "observe", ComputerID: "computer-one"})
		facadeResponse, _ := json.Marshal(interfaceprotocol.NewFacadeResponse(call, payload))
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Payload: facadeResponse})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	serveDone := make(chan error, 1)
	go func() { serveDone <- host.Serve(context.Background()) }()
	defer func() { _ = host.Close(); <-serveDone }()

	incomingHTTP := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	incoming := interfaceprotocol.NewRequest("request-one", "xallet.io/api-v1", incomingHTTP, nil)
	intent, err := json.Marshal(incoming)
	if err != nil {
		t.Fatal(err)
	}
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "request-one:interface.http",
		Operation: pluginprotocol.OperationInterfaceHTTP, Surface: pluginprotocol.SurfaceInterface,
		Plugin: "xallet.io/api-v1", PackageID: "xallet.io/api-v1", Kind: pluginprotocol.KindInterface,
		Intent: intent,
	}
	response := newHandler("xallet.io/api-v1", endpoint)(context.Background(), request)
	if !response.OK || response.Result == nil {
		t.Fatalf("external Package response = %+v", response)
	}
	var httpResponse interfaceprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &httpResponse); err != nil {
		t.Fatal(err)
	}
	if err := httpResponse.Validate(incoming); err != nil {
		t.Fatal(err)
	}
	if httpResponse.Status != http.StatusOK || !strings.Contains(string(httpResponse.Body), "computer-one") {
		t.Fatalf("unexpected HTTP response: %+v", httpResponse)
	}
}

func TestExternalV1ExtensionHandlerCallsHostFacade(t *testing.T) {
	endpoint := fmt.Sprintf("/tmp/xallet-api-extension-facade-%d.sock", os.Getpid())
	host, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		var call interfaceprotocol.FacadeCall
		if err := json.Unmarshal(request.Intent, &call); err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		payload, _ := json.Marshal(httpinterface.V1Status{Ownership: "unowned", Mode: "observe", ComputerID: "computer-two"})
		facadeResponse, _ := json.Marshal(interfaceprotocol.NewFacadeResponse(call, payload))
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Payload: facadeResponse})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	serveDone := make(chan error, 1)
	go func() { serveDone <- host.Serve(context.Background()) }()
	defer func() { _ = host.Close(); <-serveDone }()

	incomingHTTP := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	incoming := interfaceprotocol.NewRequest("extension-request", "xallet.io/api-v1", incomingHTTP, nil)
	payload, _ := json.Marshal(incoming)
	response := newExtensionHandler("xallet.io/api-v1", endpoint)(context.Background(), extension.IPCRequest{
		Protocol: extension.IPCVersion, RequestID: "extension-invoke", Operation: extension.IPCInvoke,
		Invocation: &extension.Invocation{Protocol: extension.Version, InstanceID: "instance", Generation: 1, ContributionID: "http-routes", RequestID: incoming.RequestID, Operation: "interface.http", Payload: payload},
	})
	if !response.OK {
		t.Fatalf("external extension response = %+v", response)
	}
	var httpResponse interfaceprotocol.Response
	if err := json.Unmarshal(response.Payload, &httpResponse); err != nil {
		t.Fatal(err)
	}
	if err := httpResponse.Validate(incoming); err != nil {
		t.Fatal(err)
	}
	if httpResponse.Status != http.StatusOK || !strings.Contains(string(httpResponse.Body), "computer-two") {
		t.Fatalf("unexpected extension HTTP response: %+v", httpResponse)
	}
}
