package ipc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// PluginHandler is the persistent local-socket form of the Package plugin
// protocol. A connection may carry multiple requests, so long-running
// Packages do not need to spawn for every operation.
type PluginHandler func(context.Context, pluginprotocol.Request) pluginprotocol.Response

type PluginServer struct {
	endpoint  string
	listener  net.Listener
	handler   PluginHandler
	closeOnce sync.Once
}

func NewPluginServer(endpoint string, handler PluginHandler) (*PluginServer, error) {
	if handler == nil {
		return nil, fmt.Errorf("plugin IPC handler is required")
	}
	listener, err := listenEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	return &PluginServer{endpoint: endpoint, listener: listener, handler: handler}, nil
}

func (s *PluginServer) Serve(ctx context.Context) error {
	if s == nil || s.listener == nil {
		return fmt.Errorf("plugin IPC server is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	finished := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-finished:
		}
	}()
	defer close(finished)
	for {
		connection, err := s.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept plugin IPC connection: %w", err)
		}
		go s.serveConnection(ctx, connection)
	}
}

func (s *PluginServer) serveConnection(parent context.Context, connection net.Conn) {
	defer connection.Close()
	reader := bufio.NewReader(connection)
	encoder := json.NewEncoder(connection)
	for {
		var request pluginprotocol.Request
		if err := decodePluginMessage(reader, &request); err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			_ = encoder.Encode(pluginprotocol.ErrorResponse(request, fmt.Errorf("decode plugin IPC request: %w", err)))
			return
		}
		if err := pluginprotocol.Validate(request); err != nil {
			_ = encoder.Encode(pluginprotocol.ErrorResponse(request, err))
			continue
		}
		requestContext := parent
		var cancel context.CancelFunc
		if !request.Deadline.IsZero() {
			requestContext, cancel = context.WithDeadline(parent, request.Deadline)
		}
		response := s.handler(requestContext, request)
		if cancel != nil {
			cancel()
		}
		if response.Protocol == "" {
			response.Protocol = pluginprotocol.Version
		}
		if response.RequestID == "" {
			response.RequestID = request.RequestID
		}
		if err := pluginprotocol.ValidateResponse(request, response); err != nil {
			response = pluginprotocol.ErrorResponse(request, err)
		}
		if err := encoder.Encode(response); err != nil {
			return
		}
	}
}

func (s *PluginServer) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.closeOnce.Do(func() {
		err = s.listener.Close()
		cleanupEndpoint(s.endpoint)
	})
	return err
}

// PluginClient keeps one local connection open for multiple plugin calls.
// Calls are serialized because the wire response is ordered and request IDs
// are checked before returning to the caller.
type PluginClient struct {
	connection net.Conn
	encoder    *json.Encoder
	reader     *bufio.Reader
	mu         sync.Mutex
}

func DialPlugin(ctx context.Context, endpoint string) (*PluginClient, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	connection, err := dialEndpoint(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return &PluginClient{connection: connection, encoder: json.NewEncoder(connection), reader: bufio.NewReader(connection)}, nil
}

func PluginCall(ctx context.Context, endpoint string, request pluginprotocol.Request) (pluginprotocol.Response, error) {
	client, err := DialPlugin(ctx, endpoint)
	if err != nil {
		return pluginprotocol.Response{}, err
	}
	defer client.Close()
	return client.Call(ctx, request)
}

func (c *PluginClient) Call(ctx context.Context, request pluginprotocol.Request) (pluginprotocol.Response, error) {
	if c == nil || c.connection == nil {
		return pluginprotocol.Response{}, fmt.Errorf("plugin IPC client is not configured")
	}
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.Response{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.connection.SetDeadline(deadline)
	} else {
		_ = c.connection.SetDeadline(time.Time{})
	}
	if err := c.encoder.Encode(request); err != nil {
		return pluginprotocol.Response{}, fmt.Errorf("send plugin IPC request: %w", err)
	}
	var response pluginprotocol.Response
	if err := decodePluginMessage(c.reader, &response); err != nil {
		return pluginprotocol.Response{}, fmt.Errorf("read plugin IPC response: %w", err)
	}
	if err := pluginprotocol.ValidateResponse(request, response); err != nil {
		return response, fmt.Errorf("invalid plugin IPC response: %w", err)
	}
	return response, nil
}

func (c *PluginClient) Close() error {
	if c == nil || c.connection == nil {
		return nil
	}
	return c.connection.Close()
}

// decodePluginMessage bounds each newline-delimited JSON frame independently.
// A persistent connection must not consume its message budget cumulatively.
func decodePluginMessage(reader *bufio.Reader, target any) error {
	if reader == nil {
		return fmt.Errorf("plugin IPC reader is not configured")
	}
	message := make([]byte, 0, 1024)
	for {
		part, err := reader.ReadSlice('\n')
		message = append(message, part...)
		if len(message) > maxMessageBytes {
			return fmt.Errorf("plugin IPC message exceeds %d bytes", maxMessageBytes)
		}
		if err == nil {
			break
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return err
	}
	if len(bytes.TrimSpace(message)) == 0 {
		return fmt.Errorf("plugin IPC message is empty")
	}
	if err := json.Unmarshal(message, target); err != nil {
		return fmt.Errorf("decode plugin IPC message: %w", err)
	}
	return nil
}
