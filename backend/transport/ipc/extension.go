package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	extension "github.com/akive/xallet/backend/protocol/extension"
)

// ExtensionHandler serves the distinct platform-extension process protocol.
// It must not be implemented by code that imports kernel internals.
type ExtensionHandler func(context.Context, extension.IPCRequest) extension.IPCResponse

type ExtensionServer struct {
	endpoint  string
	listener  net.Listener
	handler   ExtensionHandler
	closeOnce sync.Once
}

func NewExtensionServer(endpoint string, handler ExtensionHandler) (*ExtensionServer, error) {
	if handler == nil {
		return nil, fmt.Errorf("extension IPC handler is required")
	}
	listener, err := listenEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	return &ExtensionServer{endpoint: endpoint, listener: listener, handler: handler}, nil
}

func (s *ExtensionServer) Serve(ctx context.Context) error {
	if s == nil || s.listener == nil {
		return fmt.Errorf("extension IPC server is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-done:
		}
	}()
	defer close(done)
	for {
		connection, err := s.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept extension IPC connection: %w", err)
		}
		go s.serveConnection(ctx, connection)
	}
}

func (s *ExtensionServer) serveConnection(parent context.Context, connection net.Conn) {
	defer connection.Close()
	reader, encoder := bufio.NewReader(connection), json.NewEncoder(connection)
	for {
		var request extension.IPCRequest
		if err := decodeExtensionMessage(reader, &request); err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			_ = encoder.Encode(extension.IPCResponse{Protocol: extension.IPCVersion, RequestID: request.RequestID, Error: "invalid extension IPC request"})
			return
		}
		if err := request.Validate(); err != nil {
			_ = encoder.Encode(extension.IPCResponse{Protocol: extension.IPCVersion, RequestID: request.RequestID, Error: "invalid extension IPC request"})
			continue
		}
		response := s.handler(parent, request)
		if response.Protocol == "" {
			response.Protocol = extension.IPCVersion
		}
		if response.RequestID == "" {
			response.RequestID = request.RequestID
		}
		if err := response.Validate(request); err != nil {
			response = extension.IPCResponse{Protocol: extension.IPCVersion, RequestID: request.RequestID, Error: "invalid extension IPC response"}
		}
		if err := encoder.Encode(response); err != nil {
			return
		}
	}
}

func (s *ExtensionServer) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.closeOnce.Do(func() { err = s.listener.Close(); cleanupEndpoint(s.endpoint) })
	return err
}

type ExtensionClient struct {
	connection net.Conn
	encoder    *json.Encoder
	reader     *bufio.Reader
	mu         sync.Mutex
	closed     bool
}

// ExtensionStdioClient is the serialized client for a process-stdio
// extension. Stdio is intentionally one request at a time: unlike a socket,
// the child has one shared input/output stream and cannot be safely
// multiplexed without adding another framing and correlation layer.
type ExtensionStdioClient struct {
	reader  *bufio.Reader
	encoder *json.Encoder
	mu      sync.Mutex
	closed  bool
}

func NewExtensionStdioClient(in io.Reader, out io.Writer) (*ExtensionStdioClient, error) {
	if in == nil || out == nil {
		return nil, fmt.Errorf("extension stdio streams are required")
	}
	return &ExtensionStdioClient{reader: bufio.NewReader(in), encoder: json.NewEncoder(out)}, nil
}

func (c *ExtensionStdioClient) Call(ctx context.Context, request extension.IPCRequest) (extension.IPCResponse, error) {
	if c == nil {
		return extension.IPCResponse{}, fmt.Errorf("extension stdio client is not configured")
	}
	if err := request.Validate(); err != nil {
		return extension.IPCResponse{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return extension.IPCResponse{}, fmt.Errorf("extension stdio client is closed")
	}
	if err := ctx.Err(); err != nil {
		return extension.IPCResponse{}, err
	}
	if err := c.encoder.Encode(request); err != nil {
		return extension.IPCResponse{}, fmt.Errorf("send extension stdio request: %w", err)
	}
	var response extension.IPCResponse
	if err := decodeExtensionMessage(c.reader, &response); err != nil {
		return extension.IPCResponse{}, fmt.Errorf("read extension stdio response: %w", err)
	}
	if err := response.Validate(request); err != nil {
		return response, err
	}
	if !response.OK {
		return response, fmt.Errorf("extension stdio request failed: %s", response.Error)
	}
	return response, nil
}

func (c *ExtensionStdioClient) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

// ServeExtensionStdio serves the same extension IPC contract over stdin and
// stdout. The host owns process lifecycle; the child only owns this protocol
// loop and its contribution behavior.
func ServeExtensionStdio(ctx context.Context, in io.Reader, out io.Writer, handler ExtensionHandler) error {
	if handler == nil {
		return fmt.Errorf("extension stdio handler is required")
	}
	if in == nil || out == nil {
		return fmt.Errorf("extension stdio streams are required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reader, encoder := bufio.NewReader(in), json.NewEncoder(out)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var request extension.IPCRequest
		if err := decodeExtensionMessage(reader, &request); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if err := request.Validate(); err != nil {
			_ = encoder.Encode(extension.IPCResponse{Protocol: extension.IPCVersion, RequestID: request.RequestID, Error: "invalid extension IPC request"})
			continue
		}
		response := handler(ctx, request)
		if response.Protocol == "" {
			response.Protocol = extension.IPCVersion
		}
		if response.RequestID == "" {
			response.RequestID = request.RequestID
		}
		if err := response.Validate(request); err != nil {
			response = extension.IPCResponse{Protocol: extension.IPCVersion, RequestID: request.RequestID, Error: "invalid extension IPC response"}
		}
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
}

func DialExtension(ctx context.Context, endpoint string) (*ExtensionClient, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	connection, err := dialEndpoint(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return &ExtensionClient{connection: connection, encoder: json.NewEncoder(connection), reader: bufio.NewReader(connection)}, nil
}

func ExtensionCall(ctx context.Context, endpoint string, request extension.IPCRequest) (extension.IPCResponse, error) {
	client, err := DialExtension(ctx, endpoint)
	if err != nil {
		return extension.IPCResponse{}, err
	}
	defer client.Close()
	return client.Call(ctx, request)
}

func (c *ExtensionClient) Call(ctx context.Context, request extension.IPCRequest) (extension.IPCResponse, error) {
	if c == nil {
		return extension.IPCResponse{}, fmt.Errorf("extension IPC client is not configured")
	}
	if err := request.Validate(); err != nil {
		return extension.IPCResponse{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.connection == nil {
		return extension.IPCResponse{}, fmt.Errorf("extension IPC client is closed")
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.connection.SetDeadline(deadline)
	} else {
		_ = c.connection.SetDeadline(time.Time{})
	}
	if err := c.encoder.Encode(request); err != nil {
		return extension.IPCResponse{}, fmt.Errorf("send extension IPC request: %w", err)
	}
	var response extension.IPCResponse
	if err := decodeExtensionMessage(c.reader, &response); err != nil {
		return extension.IPCResponse{}, fmt.Errorf("read extension IPC response: %w", err)
	}
	if err := response.Validate(request); err != nil {
		return response, err
	}
	if !response.OK {
		return response, fmt.Errorf("extension IPC request failed: %s", response.Error)
	}
	return response, nil
}

func (c *ExtensionClient) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.connection == nil {
		return nil
	}
	c.closed = true
	return c.connection.Close()
}

func decodeExtensionMessage(reader *bufio.Reader, value any) error {
	return decodeJSONLine(reader, value, "extension IPC")
}
