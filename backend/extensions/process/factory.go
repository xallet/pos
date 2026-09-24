// Package process hosts an admitted platform extension in its own process.
package process

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	host "github.com/akive/xallet/backend/extensions/host"
	extension "github.com/akive/xallet/backend/protocol/extension"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

type Factory struct {
	descriptor  extension.Descriptor
	executable  string
	args        []string
	endpoint    string
	environment map[string]string
}

func New(descriptor extension.Descriptor, executable string, args []string, endpoint string, environment map[string]string) (*Factory, error) {
	if err := descriptor.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(executable) == "" || strings.TrimSpace(endpoint) == "" {
		return nil, fmt.Errorf("extension executable and IPC endpoint are required")
	}
	return &Factory{descriptor: descriptor, executable: executable, args: append([]string(nil), args...), endpoint: endpoint, environment: cloneEnvironment(environment)}, nil
}

// StdioFactory binds an extension to one supervised child process whose
// versioned IPC stream is stdin/stdout. It is intended for short or low-rate
// contributions; persistent high-throughput contributions should use the
// local socket binding instead.
type StdioFactory struct {
	descriptor  extension.Descriptor
	executable  string
	args        []string
	environment map[string]string
}

func NewStdio(descriptor extension.Descriptor, executable string, args []string, environment map[string]string) (*StdioFactory, error) {
	if err := descriptor.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(executable) == "" {
		return nil, fmt.Errorf("extension executable is required")
	}
	return &StdioFactory{descriptor: descriptor, executable: executable, args: append([]string(nil), args...), environment: cloneEnvironment(environment)}, nil
}

func (f *StdioFactory) Descriptor() extension.Descriptor { return f.descriptor }

func (f *StdioFactory) Activate(ctx context.Context, instance host.Instance) (host.Runtime, error) {
	command := exec.Command(f.executable, f.args...)
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open extension stdin: %w", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("open extension stdout: %w", err)
	}
	command.Stderr = io.Discard
	command.Env = append(os.Environ(), environmentPairs(f.environment)...)
	command.Env = append(command.Env, "XALLET_EXTENSION_MODE="+string(extension.ModeProcessStdio))
	if err := command.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start extension %s: %w", f.descriptor.ID, err)
	}
	client, err := transportipc.NewExtensionStdioClient(stdout, stdin)
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		return nil, err
	}
	runtime := &StdioRuntime{descriptor: f.descriptor, command: command, stdin: stdin, stdout: stdout, client: client, done: make(chan error, 1)}
	go func() { runtime.done <- command.Wait(); close(runtime.done) }()
	response, err := runtime.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: instance.ID + "-handshake", Operation: extension.IPCHandshake, Config: instance.Selection.Config})
	if err != nil || !matchesSelectedDescriptor(response.Descriptor, f.descriptor, instance.Selection) {
		_ = runtime.Stop(context.Background())
		if err != nil {
			return nil, fmt.Errorf("extension handshake failed: %w", err)
		}
		return nil, fmt.Errorf("extension handshake failed")
	}
	return runtime, nil
}

// StdioRuntime supervises the child process and serializes calls over its
// single bidirectional stream. The host still owns admission and generation;
// the child receives only the extension IPC envelope.
type StdioRuntime struct {
	descriptor extension.Descriptor
	command    *exec.Cmd
	stdin      io.WriteCloser
	stdout     io.ReadCloser
	client     *transportipc.ExtensionStdioClient
	done       chan error
	mu         sync.Mutex
	draining   bool
}

func (r *StdioRuntime) Invoke(ctx context.Context, invocation extension.Invocation) ([]byte, error) {
	r.mu.Lock()
	draining := r.draining
	r.mu.Unlock()
	if draining {
		return nil, fmt.Errorf("extension %s is draining", r.descriptor.ID)
	}
	response, err := r.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: invocation.RequestID, Operation: extension.IPCInvoke, Invocation: &invocation})
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), response.Payload...), nil
}

func (r *StdioRuntime) Health(ctx context.Context) error {
	_, err := r.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: "health", Operation: extension.IPCHealth})
	return err
}

func (r *StdioRuntime) Drain(ctx context.Context) error {
	r.mu.Lock()
	r.draining = true
	r.mu.Unlock()
	_, err := r.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: "drain", Operation: extension.IPCDrain})
	return err
}

func (r *StdioRuntime) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.draining {
		// Stop may be called after Drain during cleanup; retaining the flag is
		// intentional and prevents a late invocation while the process exits.
	} else {
		r.draining = true
	}
	command, done, stdin, stdout := r.command, r.done, r.stdin, r.stdout
	r.mu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}
	if stdout != nil {
		_ = stdout.Close()
	}
	if command == nil || command.Process == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = command.Process.Signal(os.Interrupt)
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		_ = command.Process.Kill()
		<-done
		return ctx.Err()
	}
}

func (r *StdioRuntime) call(ctx context.Context, request extension.IPCRequest) (extension.IPCResponse, error) {
	if r == nil || r.client == nil {
		return extension.IPCResponse{}, fmt.Errorf("extension stdio runtime is not configured")
	}
	return r.client.Call(ctx, request)
}

var _ host.Factory = (*StdioFactory)(nil)
var _ host.Invoker = (*StdioRuntime)(nil)

func (f *Factory) Descriptor() extension.Descriptor { return f.descriptor }
func (f *Factory) Activate(ctx context.Context, instance host.Instance) (host.Runtime, error) {
	if err := prepareEndpoint(f.endpoint); err != nil {
		return nil, err
	}
	command := exec.Command(f.executable, f.args...)
	command.Stdout, command.Stderr, command.Stdin = io.Discard, io.Discard, nil
	command.Env = append(os.Environ(), environmentPairs(f.environment)...)
	command.Env = append(command.Env, "XALLET_EXTENSION_IPC_ENDPOINT="+f.endpoint)
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("start extension %s: %w", f.descriptor.ID, err)
	}
	runtime := &Runtime{descriptor: f.descriptor, endpoint: f.endpoint, command: command, done: make(chan error, 1)}
	go func() { runtime.done <- command.Wait(); close(runtime.done) }()
	if err := runtime.wait(ctx); err != nil {
		_ = runtime.Stop(context.Background())
		return nil, err
	}
	client, err := transportipc.DialExtension(ctx, f.endpoint)
	if err != nil {
		_ = runtime.Stop(context.Background())
		return nil, fmt.Errorf("extension IPC client failed: %w", err)
	}
	runtime.mu.Lock()
	runtime.client = client
	runtime.mu.Unlock()
	response, err := runtime.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: instance.ID + "-handshake", Operation: extension.IPCHandshake, Config: instance.Selection.Config})
	if err != nil || !matchesSelectedDescriptor(response.Descriptor, f.descriptor, instance.Selection) {
		_ = runtime.Stop(context.Background())
		return nil, fmt.Errorf("extension handshake failed")
	}
	return runtime, nil
}

func matchesSelectedDescriptor(actual, expected extension.Descriptor, selection extension.Selection) bool {
	if actual.Protocol != extension.Version || actual.ID != expected.ID || actual.Version != expected.Version || !containsMode(actual.Modes, selection.Mode) {
		return false
	}
	for _, wanted := range expected.Contributions {
		if wanted.ID != selection.ContributionID {
			continue
		}
		for _, received := range actual.Contributions {
			if received.ID == wanted.ID && received.Point == wanted.Point && received.ContractVersion == wanted.ContractVersion && sameStrings(received.HostOperations, wanted.HostOperations) {
				return true
			}
		}
	}
	return false
}

func containsMode(values []extension.Mode, wanted extension.Mode) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

type Runtime struct {
	descriptor extension.Descriptor
	endpoint   string
	command    *exec.Cmd
	done       chan error
	client     *transportipc.ExtensionClient
	mu         sync.Mutex
	draining   bool
}

// Invoke crosses only the selected contribution envelope. The process never
// receives a live HTTP request, database, kernel object, or host credential.
func (r *Runtime) Invoke(ctx context.Context, invocation extension.Invocation) ([]byte, error) {
	r.mu.Lock()
	draining := r.draining
	r.mu.Unlock()
	if draining {
		return nil, fmt.Errorf("extension %s is draining", r.descriptor.ID)
	}
	response, err := r.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: invocation.RequestID, Operation: extension.IPCInvoke, Invocation: &invocation})
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), response.Payload...), nil
}

func (r *Runtime) Health(ctx context.Context) error {
	_, err := r.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: "health", Operation: extension.IPCHealth})
	return err
}
func (r *Runtime) Drain(ctx context.Context) error {
	r.mu.Lock()
	r.draining = true
	r.mu.Unlock()
	_, err := r.call(ctx, extension.IPCRequest{Protocol: extension.IPCVersion, RequestID: "drain", Operation: extension.IPCDrain})
	return err
}
func (r *Runtime) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	client := r.client
	r.client = nil
	r.draining = true
	command := r.command
	done := r.done
	r.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	if command == nil || command.Process == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = command.Process.Signal(os.Interrupt)
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		_ = command.Process.Kill()
		<-done
		return ctx.Err()
	}
}

func (r *Runtime) call(ctx context.Context, request extension.IPCRequest) (extension.IPCResponse, error) {
	if r == nil {
		return extension.IPCResponse{}, fmt.Errorf("extension runtime is not configured")
	}
	r.mu.Lock()
	client := r.client
	r.mu.Unlock()
	if client == nil {
		return extension.IPCResponse{}, fmt.Errorf("extension %s IPC client is unavailable", r.descriptor.ID)
	}
	return client.Call(ctx, request)
}
func (r *Runtime) wait(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		client, err := transportipc.DialExtension(deadline, r.endpoint)
		if err == nil {
			_ = client.Close()
			return nil
		}
		select {
		case <-r.done:
			return fmt.Errorf("extension exited before IPC ready")
		case <-deadline.Done():
			return deadline.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
func prepareEndpoint(endpoint string) error {
	if info, err := os.Stat(endpoint); err == nil {
		if info.IsDir() {
			return fmt.Errorf("extension IPC endpoint is a directory")
		}
		return os.Remove(endpoint)
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.MkdirAll(filepath.Dir(endpoint), 0o700)
}
func cloneEnvironment(input map[string]string) map[string]string {
	output := map[string]string{}
	for k, v := range input {
		output[k] = v
	}
	return output
}
func environmentPairs(input map[string]string) []string {
	result := make([]string, 0, len(input))
	for k, v := range input {
		result = append(result, k+"="+v)
	}
	return result
}
