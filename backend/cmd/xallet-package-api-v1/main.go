// xallet-package-api-v1 is the separately supervised HTTP Interface Package
// for Xallet's product API. xalletd owns the listener and authentication; this
// process owns only HTTP presentation and calls the typed host facade.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	extension "github.com/akive/xallet/backend/protocol/extension"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

const defaultPackageID = "xallet.io/api-v1"

var facadeSequence uint64

func main() {
	extensionEndpoint := strings.TrimSpace(os.Getenv("XALLET_EXTENSION_IPC_ENDPOINT"))
	endpoint := strings.TrimSpace(os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"))
	if endpoint == "" && extensionEndpoint == "" {
		fatal("XALLET_PACKAGE_IPC_ENDPOINT is required")
	}
	packageID := strings.TrimSpace(os.Getenv("XALLET_PACKAGE_ID"))
	if packageID == "" {
		packageID = defaultPackageID
	}
	facadeEndpoint := strings.TrimSpace(os.Getenv("XALLET_INTERFACE_FACADE_ENDPOINT"))
	if facadeEndpoint == "" {
		fatal("XALLET_INTERFACE_FACADE_ENDPOINT is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if extensionEndpoint != "" {
		server, err := transportipc.NewExtensionServer(extensionEndpoint, newExtensionHandler(packageID, facadeEndpoint))
		if err != nil {
			fatal(err.Error())
		}
		defer server.Close()
		if err := server.Serve(ctx); err != nil {
			fatal(err.Error())
		}
		return
	}
	server, err := transportipc.NewPluginServer(endpoint, newHandler(packageID, facadeEndpoint))
	if err != nil {
		fatal(err.Error())
	}
	defer server.Close()
	if err := server.Serve(ctx); err != nil {
		fatal(err.Error())
	}
}

func newExtensionHandler(packageID, facadeEndpoint string) transportipc.ExtensionHandler {
	descriptor := extension.Descriptor{Protocol: extension.Version, ID: packageID, Version: envOr("XALLET_PACKAGE_VERSION", "1.0.0"), Modes: []extension.Mode{extension.ModeProcessIPC}, Contributions: []extension.Contribution{{ID: "http-routes", Point: extension.PointAPIInterface, ContractVersion: extension.Version, HostOperations: []string{"interface.http", "interface.facade.v1"}}}}
	return func(ctx context.Context, request extension.IPCRequest) extension.IPCResponse {
		switch request.Operation {
		case extension.IPCHandshake:
			return extension.IPCResponse{OK: true, Descriptor: descriptor}
		case extension.IPCHealth, extension.IPCDrain:
			return extension.IPCResponse{OK: true}
		case extension.IPCInvoke:
			if request.Invocation == nil || request.Invocation.Operation != "interface.http" {
				return extension.IPCResponse{Error: "unsupported extension invocation"}
			}
			var incoming interfaceprotocol.Request
			if err := json.Unmarshal(request.Invocation.Payload, &incoming); err != nil {
				return extension.IPCResponse{Error: "invalid HTTP invocation"}
			}
			if err := incoming.Validate(); err != nil {
				return extension.IPCResponse{Error: "invalid HTTP invocation"}
			}
			caller := newFacadeCaller(packageID, facadeEndpoint, incoming.RequestID)
			response := invokeHTTPHandler(ctx, httpinterface.NewV1Handler(httpinterface.NewRemoteFacade(packageID, caller)), incoming)
			payload, _ := json.Marshal(response)
			return extension.IPCResponse{OK: true, Payload: payload}
		default:
			return extension.IPCResponse{Error: "unsupported extension operation"}
		}
	}
}

func newHandler(packageID, facadeEndpoint string) transportipc.PluginHandler {
	descriptor := pluginprotocol.Descriptor{
		ID: packageID, Version: envOr("XALLET_PACKAGE_VERSION", "1.0.0"),
		Protocol:     pluginprotocol.Version,
		Roles:        []string{"organizer"},
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindInterface},
		Surfaces:     pluginprotocol.DescriptorSurfaces(pluginprotocol.SurfaceInterface, pluginprotocol.SurfaceObservation),
		Capabilities: []string{pluginprotocol.CapabilityInterfaceHTTP, string(pluginprotocol.CapabilityHealth)},
	}
	return func(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
		switch request.Operation {
		case pluginprotocol.OperationHandshake:
			return pluginprotocol.NewHandshakeResponse(request, descriptor)
		case pluginprotocol.OperationHealth:
			if request.Surface != pluginprotocol.SurfaceObservation {
				return pluginprotocol.ErrorResponse(request, errors.New("Interface health requires the observation surface"))
			}
			return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy"})
		case pluginprotocol.OperationInterfaceHTTP:
			return handleHTTP(ctx, request, packageID, facadeEndpoint)
		default:
			return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported Interface Package operation %q", request.Operation))
		}
	}
}

func handleHTTP(ctx context.Context, request pluginprotocol.Request, packageID, facadeEndpoint string) pluginprotocol.Response {
	if request.Surface != pluginprotocol.SurfaceInterface {
		return pluginprotocol.ErrorResponse(request, errors.New("Interface HTTP requires the interface surface"))
	}
	var incoming interfaceprotocol.Request
	if err := json.Unmarshal(request.Intent, &incoming); err != nil {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("decode HTTP Interface request: %w", err))
	}
	if err := incoming.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	caller := newFacadeCaller(packageID, facadeEndpoint, incoming.RequestID)
	handler := httpinterface.NewV1Handler(httpinterface.NewRemoteFacade(packageID, caller))
	response := invokeHTTPHandler(ctx, handler, incoming)
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Payload: payload})
}

func invokeHTTPHandler(ctx context.Context, handler http.Handler, incoming interfaceprotocol.Request) interfaceprotocol.Response {
	if handler == nil {
		return interfaceprotocol.ErrorResponse(incoming, errors.New("Interface HTTP handler is unavailable"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !incoming.Deadline.IsZero() {
		if deadline, ok := ctx.Deadline(); !ok || incoming.Deadline.Before(deadline) {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, incoming.Deadline)
			defer cancel()
		}
	}
	request := httptest.NewRequest(incoming.Method, "http://xallet"+incoming.Path, bytes.NewReader(incoming.Body)).WithContext(ctx)
	request.URL.RawQuery = incoming.Query
	for name, values := range incoming.Headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return interfaceprotocol.NewResponse(incoming, recorder.Code, recorder.Header(), recorder.Body.Bytes())
}

func newFacadeCaller(packageID, endpoint, requestID string) httpinterface.FacadeCaller {
	return func(ctx context.Context, method string, payload []byte) ([]byte, error) {
		sequence := atomic.AddUint64(&facadeSequence, 1)
		callID := fmt.Sprintf("%s:facade:%d", requestID, sequence)
		var deadline time.Time
		if ctx != nil {
			deadline, _ = ctx.Deadline()
		}
		call := interfaceprotocol.NewFacadeCall(callID, packageID, method, payload, deadline)
		if err := call.Validate(); err != nil {
			return nil, err
		}
		intent, err := json.Marshal(call)
		if err != nil {
			return nil, err
		}
		request := pluginprotocol.Request{
			Protocol: pluginprotocol.Version, RequestID: callID,
			Operation: pluginprotocol.OperationInterfaceFacadeCall,
			Surface:   pluginprotocol.SurfaceInterface,
			Plugin:    packageID, PackageID: packageID, Kind: pluginprotocol.KindInterface,
			Intent:   intent,
			Deadline: deadline,
		}
		response, err := transportipc.PluginCall(ctx, endpoint, request)
		if err != nil {
			return nil, err
		}
		if !response.OK {
			return nil, errors.New(response.Error)
		}
		if response.Result == nil || len(response.Result.Payload) == 0 {
			return nil, errors.New("Interface host facade returned no response")
		}
		var facadeResponse interfaceprotocol.FacadeResponse
		if err := json.Unmarshal(response.Result.Payload, &facadeResponse); err != nil {
			return nil, fmt.Errorf("decode Interface facade response: %w", err)
		}
		if err := facadeResponse.Validate(call); err != nil {
			return nil, err
		}
		if !facadeResponse.OK {
			return nil, errors.New(facadeResponse.Error)
		}
		return append([]byte(nil), facadeResponse.Payload...), nil
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func fatal(message string) {
	_, _ = fmt.Fprintln(os.Stderr, "xallet-package-api-v1:", message)
	os.Exit(1)
}
