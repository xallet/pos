// Package ipc provides the local process boundary for Xallet Packages.
// Package projects use this package instead of importing kernel internals.
package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/akive/xallet/backend/protocol"
)

const maxMessageBytes = 8 << 20

type Handler func(context.Context, protocol.Request) protocol.Response

type Server struct {
	endpoint  string
	listener  net.Listener
	handler   Handler
	closeOnce sync.Once
}

func NewServer(endpoint string, handler Handler) (*Server, error) {
	if handler == nil {
		return nil, fmt.Errorf("IPC handler is required")
	}
	listener, err := listenEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	return &Server{endpoint: endpoint, listener: listener, handler: handler}, nil
}

func (s *Server) Serve(ctx context.Context) error {
	if s == nil || s.listener == nil {
		return fmt.Errorf("IPC server is not configured")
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
			return fmt.Errorf("accept Package IPC connection: %w", err)
		}
		go s.serveConnection(ctx, connection)
	}
}

func (s *Server) serveConnection(parent context.Context, connection net.Conn) {
	defer connection.Close()
	decoder := json.NewDecoder(io.LimitReader(connection, maxMessageBytes))
	var request protocol.Request
	if err := decoder.Decode(&request); err != nil {
		_ = json.NewEncoder(connection).Encode(protocol.Response{
			Protocol: protocol.PackageProtocolVersion,
			OK:       false,
			Error:    &protocol.Error{Code: "invalid_request", Message: err.Error()},
		})
		return
	}
	if err := protocol.ValidateRequest(request); err != nil {
		_ = json.NewEncoder(connection).Encode(protocol.Response{
			Protocol:  protocol.PackageProtocolVersion,
			RequestID: request.RequestID,
			OK:        false,
			Error:     &protocol.Error{Code: "invalid_request", Message: err.Error()},
		})
		return
	}
	requestContext := parent
	var cancel context.CancelFunc
	if !request.Deadline.IsZero() {
		requestContext, cancel = context.WithDeadline(parent, request.Deadline)
		defer cancel()
	}
	response := s.handler(requestContext, request)
	if response.Protocol == "" {
		response.Protocol = protocol.PackageProtocolVersion
	}
	if response.RequestID == "" {
		response.RequestID = request.RequestID
	}
	_ = json.NewEncoder(connection).Encode(response)
}

func (s *Server) Close() error {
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

func Call(ctx context.Context, endpoint string, request protocol.Request) (protocol.Response, error) {
	if err := protocol.ValidateRequest(request); err != nil {
		return protocol.Response{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	connection, err := dialEndpoint(ctx, endpoint)
	if err != nil {
		return protocol.Response{}, err
	}
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return protocol.Response{}, fmt.Errorf("send Package IPC request: %w", err)
	}
	var response protocol.Response
	if err := json.NewDecoder(io.LimitReader(connection, maxMessageBytes)).Decode(&response); err != nil {
		return protocol.Response{}, fmt.Errorf("read Package IPC response: %w", err)
	}
	if err := protocol.ValidateResponse(request, response); err != nil {
		return response, fmt.Errorf("invalid Package IPC response: %w", err)
	}
	return response, nil
}
