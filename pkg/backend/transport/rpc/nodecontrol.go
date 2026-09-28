package rpc

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/xallet/xallet/protocol/nodecontrol"
)

// NodeControlHandler handles a versioned trusted-Node command. It is separate
// from Package handlers because Node authority is a kernel concern rather than
// a Computer Package role.
type NodeControlHandler func(context.Context, nodecontrol.Request) nodecontrol.Response

type NodeControlServerConfig struct {
	Listener      net.Listener
	ListenAddress string
	NodeID        string

	AllowedPeerNodeIDs []string
	VerifyPeer         PeerCertificateVerifier
	TLSConfig          *tls.Config
	Handler            NodeControlHandler
	HandshakeTimeout   time.Duration
}

type NodeControlServer struct {
	nodeID           string
	listener         net.Listener
	handler          NodeControlHandler
	closeOnce        sync.Once
	handshakeTimeout time.Duration
}

func NewNodeControlServer(config NodeControlServerConfig) (*NodeControlServer, error) {
	if config.Handler == nil {
		return nil, fmt.Errorf("Node-control RPC handler is required")
	}
	if strings.TrimSpace(config.NodeID) == "" {
		return nil, fmt.Errorf("Node-control RPC server Node ID is required")
	}
	allowed := allowedNodeIDSet(config.AllowedPeerNodeIDs)
	if len(allowed) == 0 && config.VerifyPeer == nil {
		return nil, fmt.Errorf("Node-control RPC server must allow at least one peer Node ID")
	}
	tlsConfig, err := serverTLSConfig(config.TLSConfig, allowed, config.VerifyPeer)
	if err != nil {
		return nil, err
	}
	listener := config.Listener
	if listener == nil {
		if strings.TrimSpace(config.ListenAddress) == "" {
			return nil, fmt.Errorf("Node-control RPC listen address is required")
		}
		listener, err = net.Listen("tcp", config.ListenAddress)
		if err != nil {
			return nil, fmt.Errorf("listen for Node-control RPC: %w", err)
		}
	}
	handshakeTimeout := config.HandshakeTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = defaultHandshakeTimeout
	}
	return &NodeControlServer{
		nodeID:           strings.TrimSpace(config.NodeID),
		listener:         tls.NewListener(listener, tlsConfig),
		handler:          config.Handler,
		handshakeTimeout: handshakeTimeout,
	}, nil
}

func (s *NodeControlServer) Addr() net.Addr {
	if s == nil || s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

func (s *NodeControlServer) Serve(ctx context.Context) error {
	if s == nil || s.listener == nil {
		return fmt.Errorf("Node-control RPC server is not configured")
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
			return fmt.Errorf("accept Node-control RPC connection: %w", err)
		}
		tlsConnection, ok := connection.(*tls.Conn)
		if !ok {
			_ = connection.Close()
			return fmt.Errorf("Node-control RPC listener returned a non-TLS connection")
		}
		handshakeContext, cancelHandshake := context.WithTimeout(ctx, s.handshakeTimeout)
		err = tlsConnection.HandshakeContext(handshakeContext)
		cancelHandshake()
		if err != nil {
			_ = connection.Close()
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		go s.serveConnection(ctx, tlsConnection)
	}
}

func (s *NodeControlServer) serveConnection(parent context.Context, connection *tls.Conn) {
	defer connection.Close()
	certificates := connection.ConnectionState().PeerCertificates
	peerNodeID, err := nodeIDFromPeerCertificates(certificates)
	if err != nil {
		return
	}
	parent = context.WithValue(parent, peerNodeIDContextKey{}, peerNodeID)
	parent = context.WithValue(parent, peerCertificateContextKey{}, certificates[0])
	decoder := json.NewDecoder(io.LimitReader(connection, maxMessageBytes))
	var request nodecontrol.Request
	if err := decoder.Decode(&request); err != nil {
		writeNodeControlErrorResponse(connection, "invalid_request", err.Error(), "")
		return
	}
	if err := nodecontrol.ValidateRequest(request); err != nil {
		writeNodeControlErrorResponse(connection, "invalid_request", err.Error(), request.RequestID)
		return
	}
	if request.TargetNodeID != s.nodeID {
		writeNodeControlErrorResponse(connection, "node_mismatch", "Node-control request targets a different Node", request.RequestID)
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
		response.Protocol = nodecontrol.ProtocolVersion
	}
	if response.RequestID == "" {
		response.RequestID = request.RequestID
	}
	_ = json.NewEncoder(connection).Encode(response)
}

func (s *NodeControlServer) Close() error {
	if s == nil || s.listener == nil {
		return nil
	}
	var err error
	s.closeOnce.Do(func() { err = s.listener.Close() })
	return err
}

// CallNodeControl sends a trusted-Node command over the same authenticated
// mTLS connection model used by remote Package RPC.
func CallNodeControl(ctx context.Context, config ClientConfig, request nodecontrol.Request) (nodecontrol.Response, error) {
	if err := nodecontrol.ValidateRequest(request); err != nil {
		return nodecontrol.Response{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(config.Address) == "" {
		return nodecontrol.Response{}, fmt.Errorf("Node-control RPC address is required")
	}
	if strings.TrimSpace(config.ExpectedServerNodeID) == "" {
		return nodecontrol.Response{}, fmt.Errorf("expected Node-control RPC server Node ID is required")
	}
	tlsConfig, err := clientTLSConfig(config.TLSConfig, config.ExpectedServerNodeID)
	if err != nil {
		return nodecontrol.Response{}, err
	}
	connection, err := (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", config.Address)
	if err != nil {
		return nodecontrol.Response{}, fmt.Errorf("dial Node-control RPC: %w", err)
	}
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return nodecontrol.Response{}, fmt.Errorf("send Node-control RPC request: %w", err)
	}
	var response nodecontrol.Response
	if err := json.NewDecoder(io.LimitReader(connection, maxMessageBytes)).Decode(&response); err != nil {
		return nodecontrol.Response{}, fmt.Errorf("read Node-control RPC response: %w", err)
	}
	if err := nodecontrol.ValidateResponse(request, response); err != nil {
		return response, fmt.Errorf("invalid Node-control RPC response: %w", err)
	}
	return response, nil
}

func writeNodeControlErrorResponse(writer io.Writer, code, message, requestID string) {
	_ = json.NewEncoder(writer).Encode(nodecontrol.Response{
		Protocol:  nodecontrol.ProtocolVersion,
		RequestID: requestID,
		OK:        false,
		Error:     &nodecontrol.Error{Code: code, Message: message},
	})
}
