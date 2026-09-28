package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	peerroute "github.com/xallet/xallet/protocol/peerroute"
)

// PeerRouteFacadeHandler serves the host-only callback used by the selected
// peer-route Organizer to request one digest-bound signature and Host permit.
type PeerRouteFacadeHandler func(context.Context, peerroute.FacadeRequest) peerroute.FacadeResponse

type PeerRouteFacadeServer struct {
	endpoint  string
	listener  net.Listener
	handler   PeerRouteFacadeHandler
	closeOnce sync.Once
}

func NewPeerRouteFacadeServer(endpoint string, handler PeerRouteFacadeHandler) (*PeerRouteFacadeServer, error) {
	if handler == nil {
		return nil, fmt.Errorf("peer-route facade handler is required")
	}
	listener, err := listenEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	return &PeerRouteFacadeServer{endpoint: endpoint, listener: listener, handler: handler}, nil
}

func (server *PeerRouteFacadeServer) Serve(ctx context.Context) error {
	if server == nil || server.listener == nil {
		return fmt.Errorf("peer-route facade server is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	finished := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = server.Close()
		case <-finished:
		}
	}()
	defer close(finished)
	for {
		connection, err := server.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept peer-route facade connection: %w", err)
		}
		go server.serveConnection(ctx, connection)
	}
}

func (server *PeerRouteFacadeServer) serveConnection(ctx context.Context, connection net.Conn) {
	defer connection.Close()
	decoder := json.NewDecoder(io.LimitReader(connection, maxMessageBytes))
	encoder := json.NewEncoder(connection)
	var request peerroute.FacadeRequest
	if err := decoder.Decode(&request); err != nil {
		_ = encoder.Encode(peerroute.ErrorFacadeResponse(request, "invalid peer-route facade request"))
		return
	}
	if err := request.Validate(); err != nil {
		_ = encoder.Encode(peerroute.ErrorFacadeResponse(request, "invalid peer-route facade request"))
		return
	}
	requestContext := ctx
	var cancel context.CancelFunc
	if !request.Deadline.IsZero() {
		requestContext, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	response := server.handler(requestContext, request)
	if response.Protocol == "" {
		response.Protocol = peerroute.FacadeVersion
	}
	if response.RequestID == "" {
		response.RequestID = request.RequestID
	}
	if err := response.Validate(request); err != nil {
		response = peerroute.ErrorFacadeResponse(request, "invalid peer-route facade response")
	}
	_ = encoder.Encode(response)
}

func (server *PeerRouteFacadeServer) Close() error {
	if server == nil {
		return nil
	}
	var err error
	server.closeOnce.Do(func() {
		err = server.listener.Close()
		cleanupEndpoint(server.endpoint)
	})
	return err
}

func PeerRouteFacadeCall(ctx context.Context, endpoint string, request peerroute.FacadeRequest) (peerroute.FacadeResponse, error) {
	if err := request.Validate(); err != nil {
		return peerroute.FacadeResponse{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	connection, err := dialEndpoint(ctx, endpoint)
	if err != nil {
		return peerroute.FacadeResponse{}, err
	}
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return peerroute.FacadeResponse{}, fmt.Errorf("send peer-route facade request: %w", err)
	}
	var response peerroute.FacadeResponse
	if err := json.NewDecoder(io.LimitReader(connection, maxMessageBytes)).Decode(&response); err != nil {
		return peerroute.FacadeResponse{}, fmt.Errorf("read peer-route facade response: %w", err)
	}
	if err := response.Validate(request); err != nil {
		return response, fmt.Errorf("invalid peer-route facade response: %w", err)
	}
	return response, nil
}
