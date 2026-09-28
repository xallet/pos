package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

// SecretDeliveryHandler serves the dedicated private transport used to place
// one short-lived secret into an authorized Package process. This is separate
// from the Package plugin protocol by design: secret values must never enter
// normal Package request or response payloads.
type SecretDeliveryHandler func(context.Context, secretdelivery.Request) secretdelivery.Response

type SecretDeliveryServer struct {
	endpoint  string
	listener  net.Listener
	handler   SecretDeliveryHandler
	closeOnce sync.Once
}

func NewSecretDeliveryServer(endpoint string, handler SecretDeliveryHandler) (*SecretDeliveryServer, error) {
	if handler == nil {
		return nil, fmt.Errorf("secret delivery handler is required")
	}
	listener, err := listenEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	return &SecretDeliveryServer{endpoint: endpoint, listener: listener, handler: handler}, nil
}

func (s *SecretDeliveryServer) Serve(ctx context.Context) error {
	if s == nil || s.listener == nil {
		return fmt.Errorf("secret delivery server is not configured")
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
			return fmt.Errorf("accept secret delivery connection: %w", err)
		}
		go s.serveConnection(ctx, connection)
	}
}

func (s *SecretDeliveryServer) serveConnection(parent context.Context, connection net.Conn) {
	defer connection.Close()
	decoder := json.NewDecoder(io.LimitReader(connection, maxMessageBytes))
	encoder := json.NewEncoder(connection)
	var request secretdelivery.Request
	if err := decoder.Decode(&request); err != nil {
		_ = encoder.Encode(secretdelivery.ErrorResponse(request, "invalid secret delivery request"))
		return
	}
	if err := request.Validate(); err != nil {
		_ = encoder.Encode(secretdelivery.ErrorResponse(request, "invalid secret delivery request"))
		return
	}
	response := s.handler(parent, request)
	if response.Protocol == "" {
		response.Protocol = secretdelivery.Version
	}
	if response.RequestID == "" {
		response.RequestID = request.RequestID
	}
	if err := response.Validate(request); err != nil {
		response = secretdelivery.ErrorResponse(request, "invalid secret delivery response")
	}
	_ = encoder.Encode(response)
}

func (s *SecretDeliveryServer) Close() error {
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

// SecretDeliveryCall resolves one secret through the dedicated endpoint. It
// intentionally returns a typed response rather than plugin.Result.
func SecretDeliveryCall(ctx context.Context, endpoint string, request secretdelivery.Request) (secretdelivery.Response, error) {
	if err := request.Validate(); err != nil {
		return secretdelivery.Response{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	connection, err := dialEndpoint(ctx, endpoint)
	if err != nil {
		return secretdelivery.Response{}, err
	}
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return secretdelivery.Response{}, fmt.Errorf("send secret delivery request: %w", err)
	}
	var response secretdelivery.Response
	if err := json.NewDecoder(io.LimitReader(connection, maxMessageBytes)).Decode(&response); err != nil {
		return secretdelivery.Response{}, fmt.Errorf("read secret delivery response: %w", err)
	}
	if err := response.Validate(request); err != nil {
		return response, fmt.Errorf("invalid secret delivery response: %w", err)
	}
	return response, nil
}
