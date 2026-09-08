package httpinterface

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
)

// ProcessInvoker is the narrow host call exposed to a process-backed HTTP
// Interface Package. It carries a typed HTTP request, never a Facade, store,
// engine, credential, or live host object.
type ProcessInvoker func(context.Context, interfaceprotocol.Request) (interfaceprotocol.Response, error)

// NewProcessPlugin creates an HTTP Interface Package backed by a separate
// process. The process receives requests through ProcessInvoker and remains
// behind the host's authentication and routing boundary.
func NewProcessPlugin(descriptor Descriptor, invoke ProcessInvoker) Plugin {
	return processPlugin{descriptor: descriptor, invoke: invoke}
}

type processPlugin struct {
	descriptor Descriptor
	invoke     ProcessInvoker
}

func (plugin processPlugin) Descriptor() Descriptor { return plugin.descriptor }

func (plugin processPlugin) Routes(_ Facade) []Route {
	if plugin.invoke == nil || strings.TrimSpace(plugin.descriptor.Prefix) == "" {
		return nil
	}
	prefix := strings.TrimRight(strings.TrimSpace(plugin.descriptor.Prefix), "/")
	return []Route{{Pattern: prefix + "/", Handler: plugin.handler()}}
}

func (plugin processPlugin) handler() http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := readProcessBody(request.Body)
		if err != nil {
			http.Error(writer, "Interface request body is too large", http.StatusRequestEntityTooLarge)
			return
		}
		wireRequest := interfaceprotocol.NewRequest(
			requestID(request), plugin.descriptor.ID, request, body,
		)
		if err := wireRequest.Validate(); err != nil {
			http.Error(writer, "invalid Interface request", http.StatusBadRequest)
			return
		}
		wireResponse, err := plugin.invoke(request.Context(), wireRequest)
		if err != nil {
			http.Error(writer, "Interface Package unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := wireResponse.Validate(wireRequest); err != nil {
			http.Error(writer, "invalid Interface response", http.StatusBadGateway)
			return
		}
		for name, values := range wireResponse.Headers {
			for _, value := range values {
				writer.Header().Add(name, value)
			}
		}
		writer.WriteHeader(wireResponse.Status)
		_, _ = writer.Write(wireResponse.Body)
	})
}

func readProcessBody(body io.ReadCloser) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	defer body.Close()
	limited := io.LimitReader(body, interfaceprotocol.MaxBodyBytes+1)
	contents, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(contents) > interfaceprotocol.MaxBodyBytes {
		return nil, errors.New("Interface request body exceeds limit")
	}
	return contents, nil
}

func requestID(request *http.Request) string {
	if value := strings.TrimSpace(request.Header.Get("X-Request-Id")); value != "" {
		return value
	}
	return "http-" + strings.TrimSpace(request.Method) + "-" + strings.Trim(strings.ReplaceAll(request.URL.Path, "/", "-"), "-")
}
