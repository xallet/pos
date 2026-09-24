package httpbinding

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	host "github.com/akive/xallet/backend/extensions/host"
	process "github.com/akive/xallet/backend/extensions/process"
	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	extension "github.com/akive/xallet/backend/protocol/extension"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
)

// ProcessFactory binds a selected process-ipc extension to the API-interface
// contribution without leaking the Kernel facade into the child process.
type ProcessFactory struct {
	descriptor  extension.Descriptor
	executable  string
	args        []string
	endpoint    string
	prefix      string
	environment map[string]string
}

// StdioFactory adapts a process-stdio extension to the HTTP contribution
// contract. The public listener and HTTP policy remain host-owned exactly as
// they are for the socket binding.
type StdioFactory struct {
	descriptor  extension.Descriptor
	executable  string
	args        []string
	prefix      string
	environment map[string]string
}

func NewStdio(descriptor extension.Descriptor, executable string, args []string, prefix string) (*StdioFactory, error) {
	return NewStdioWithEnvironment(descriptor, executable, args, prefix, nil)
}

func NewStdioWithEnvironment(descriptor extension.Descriptor, executable string, args []string, prefix string, environment map[string]string) (*StdioFactory, error) {
	if descriptor.Protocol != extension.Version || prefix == "" {
		return nil, fmt.Errorf("extension HTTP descriptor and prefix are required")
	}
	return &StdioFactory{descriptor: descriptor, executable: executable, args: append([]string(nil), args...), prefix: prefix, environment: environment}, nil
}

func (f *StdioFactory) Descriptor() extension.Descriptor { return f.descriptor }
func (f *StdioFactory) Prefix() string                   { return f.prefix }
func (f *StdioFactory) Activate(ctx context.Context, instance host.Instance) (host.Runtime, error) {
	factory, err := process.NewStdio(f.descriptor, f.executable, f.args, f.environment)
	if err != nil {
		return nil, err
	}
	activated, err := factory.Activate(ctx, instance)
	if err != nil {
		return nil, err
	}
	runtime, ok := activated.(processInvoker)
	if !ok {
		return nil, fmt.Errorf("extension stdio process runtime is unavailable")
	}
	processRuntime := &processHTTPRuntime{runtime: runtime}
	plugin := httpinterface.NewProcessPlugin(httpinterface.Descriptor{ID: f.descriptor.ID, Version: f.descriptor.Version, Prefix: f.prefix}, func(ctx context.Context, request interfaceprotocol.Request) (interfaceprotocol.Response, error) {
		payload, err := json.Marshal(request)
		if err != nil {
			return interfaceprotocol.Response{}, err
		}
		result, err := processRuntime.invoke(ctx, extension.Invocation{Protocol: extension.Version, InstanceID: instance.ID, Generation: instance.Generation, ContributionID: instance.Selection.ContributionID, RequestID: request.RequestID, Operation: "interface.http", Payload: payload})
		if err != nil {
			return interfaceprotocol.Response{}, err
		}
		var response interfaceprotocol.Response
		if err := json.Unmarshal(result, &response); err != nil {
			return interfaceprotocol.Response{}, err
		}
		return response, response.Validate(request)
	})
	processRuntime.plugin = plugin
	return processRuntime, nil
}

func NewProcess(descriptor extension.Descriptor, executable string, args []string, endpoint, prefix string) (*ProcessFactory, error) {
	return NewProcessWithEnvironment(descriptor, executable, args, endpoint, prefix, nil)
}
func NewProcessWithEnvironment(descriptor extension.Descriptor, executable string, args []string, endpoint, prefix string, environment map[string]string) (*ProcessFactory, error) {
	if descriptor.Protocol != extension.Version || prefix == "" {
		return nil, fmt.Errorf("extension HTTP descriptor and prefix are required")
	}
	return &ProcessFactory{descriptor: descriptor, executable: executable, args: append([]string(nil), args...), endpoint: endpoint, prefix: prefix, environment: environment}, nil
}
func (f *ProcessFactory) Descriptor() extension.Descriptor { return f.descriptor }
func (f *ProcessFactory) Prefix() string                   { return f.prefix }
func (f *ProcessFactory) Activate(ctx context.Context, instance host.Instance) (host.Runtime, error) {
	factory, err := process.New(f.descriptor, f.executable, f.args, f.endpoint, f.environment)
	if err != nil {
		return nil, err
	}
	activated, err := factory.Activate(ctx, instance)
	if err != nil {
		return nil, err
	}
	runtime, ok := activated.(processInvoker)
	if !ok {
		return nil, fmt.Errorf("extension process runtime is unavailable")
	}
	processRuntime := &processHTTPRuntime{runtime: runtime}
	plugin := httpinterface.NewProcessPlugin(httpinterface.Descriptor{ID: f.descriptor.ID, Version: f.descriptor.Version, Prefix: f.prefix}, func(ctx context.Context, request interfaceprotocol.Request) (interfaceprotocol.Response, error) {
		payload, err := json.Marshal(request)
		if err != nil {
			return interfaceprotocol.Response{}, err
		}
		result, err := processRuntime.invoke(ctx, extension.Invocation{Protocol: extension.Version, InstanceID: instance.ID, Generation: instance.Generation, ContributionID: instance.Selection.ContributionID, RequestID: request.RequestID, Operation: "interface.http", Payload: payload})
		if err != nil {
			return interfaceprotocol.Response{}, err
		}
		var response interfaceprotocol.Response
		if err := json.Unmarshal(result, &response); err != nil {
			return interfaceprotocol.Response{}, err
		}
		return response, response.Validate(request)
	})
	processRuntime.plugin = plugin
	return processRuntime, nil
}

type processHTTPRuntime struct {
	runtime processInvoker
	plugin  httpinterface.Plugin
	gateMu  sync.RWMutex
	gate    host.InvocationGate
}

func (r *processHTTPRuntime) Plugin() httpinterface.Plugin { return r.plugin }

func (r *processHTTPRuntime) Health(ctx context.Context) error { return r.runtime.Health(ctx) }
func (r *processHTTPRuntime) Drain(ctx context.Context) error  { return r.runtime.Drain(ctx) }
func (r *processHTTPRuntime) Stop(ctx context.Context) error   { return r.runtime.Stop(ctx) }

// Invoke keeps the host registry's Invoker contract on the adapter. The
// registry has already performed generation and admission checks before this
// method is called; the adapter's request path uses invoke below so it can
// apply the same gate when a public HTTP request arrives.
func (r *processHTTPRuntime) Invoke(ctx context.Context, invocation extension.Invocation) ([]byte, error) {
	return r.runtime.Invoke(ctx, invocation)
}

func (r *processHTTPRuntime) SetInvocationGate(gate host.InvocationGate) {
	r.gateMu.Lock()
	r.gate = gate
	r.gateMu.Unlock()
}

func (r *processHTTPRuntime) invoke(ctx context.Context, invocation extension.Invocation) ([]byte, error) {
	r.gateMu.RLock()
	gate := r.gate
	r.gateMu.RUnlock()
	if gate != nil {
		return gate(ctx, invocation)
	}
	return r.runtime.Invoke(ctx, invocation)
}

type processInvoker interface {
	host.Runtime
	Invoke(context.Context, extension.Invocation) ([]byte, error)
}
