// Package rpc provides the authenticated remote process boundary for Xallet
// Packages running on a trusted Node.
package rpc

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/xallet/xallet/protocol"
)

const maxMessageBytes = 8 << 20

const defaultHandshakeTimeout = 10 * time.Second

type Handler func(context.Context, protocol.Request) protocol.Response

// PeerCertificateVerifier admits a presented certificate after TLS has bound
// it to an Xallet Node ID. It supports dynamic paired-Node trust without
// weakening the mutual-TLS requirement: callers must validate the exact
// certificate or another durable trust anchor.
type PeerCertificateVerifier func(nodeID string, certificate *x509.Certificate) error

type peerNodeIDContextKey struct{}
type peerCertificateContextKey struct{}

// PeerNodeID returns the Xallet Node identity authenticated by the RPC TLS
// connection. Handlers should bind any source identity in their payload to
// this value before authorizing a Node-to-Node operation.
func PeerNodeID(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	nodeID, ok := ctx.Value(peerNodeIDContextKey{}).(string)
	return nodeID, ok && nodeID != ""
}

// PeerCertificate returns the certificate that mutual TLS authenticated for
// this request. Most handlers need only PeerNodeID; the one-time guest
// enrollment ceremony also binds the claimed public certificate to this exact
// TLS peer before it creates a durable Node record.
func PeerCertificate(ctx context.Context) (*x509.Certificate, bool) {
	if ctx == nil {
		return nil, false
	}
	certificate, ok := ctx.Value(peerCertificateContextKey{}).(*x509.Certificate)
	return certificate, ok && certificate != nil
}

type ServerConfig struct {
	// Listener is useful for callers that need to select an ephemeral port.
	// When it is nil, ListenAddress is used to create a TCP listener.
	Listener net.Listener

	ListenAddress string
	NodeID        string
	// AllowedPeerNodeIDs is the explicit trust boundary for this RPC server.
	AllowedPeerNodeIDs []string
	// VerifyPeer is required when trust changes while the RPC server is
	// running and no static ClientCAs pool can represent the current paired
	// Node set. It receives the certificate after a client certificate has
	// been required by TLS.
	VerifyPeer       PeerCertificateVerifier
	TLSConfig        *tls.Config
	Handler          Handler
	HandshakeTimeout time.Duration
}

type ClientConfig struct {
	Address              string
	ExpectedServerNodeID string
	TLSConfig            *tls.Config
}

type Server struct {
	nodeID           string
	listener         net.Listener
	handler          Handler
	closeOnce        sync.Once
	handshakeTimeout time.Duration
}

func NewServer(config ServerConfig) (*Server, error) {
	if config.Handler == nil {
		return nil, fmt.Errorf("RPC handler is required")
	}
	if strings.TrimSpace(config.NodeID) == "" {
		return nil, fmt.Errorf("RPC server Node ID is required")
	}
	allowed := allowedNodeIDSet(config.AllowedPeerNodeIDs)
	if len(allowed) == 0 && config.VerifyPeer == nil {
		return nil, fmt.Errorf("RPC server must allow at least one peer Node ID")
	}
	handshakeTimeout := config.HandshakeTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = defaultHandshakeTimeout
	}
	tlsConfig, err := serverTLSConfig(config.TLSConfig, allowed, config.VerifyPeer)
	if err != nil {
		return nil, err
	}

	listener := config.Listener
	if listener == nil {
		if strings.TrimSpace(config.ListenAddress) == "" {
			return nil, fmt.Errorf("RPC listen address is required")
		}
		listener, err = net.Listen("tcp", config.ListenAddress)
		if err != nil {
			return nil, fmt.Errorf("listen for Package RPC: %w", err)
		}
	}
	return &Server{
		nodeID:           strings.TrimSpace(config.NodeID),
		listener:         tls.NewListener(listener, tlsConfig),
		handler:          config.Handler,
		handshakeTimeout: handshakeTimeout,
	}, nil
}

func allowedNodeIDSet(values []string) map[string]struct{} {
	allowed := make(map[string]struct{}, len(values))
	for _, nodeID := range values {
		nodeID = strings.TrimSpace(nodeID)
		if nodeID != "" {
			allowed[nodeID] = struct{}{}
		}
	}
	return allowed
}

func (s *Server) Addr() net.Addr {
	if s == nil || s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

func (s *Server) Serve(ctx context.Context) error {
	if s == nil || s.listener == nil {
		return fmt.Errorf("RPC server is not configured")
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
			return fmt.Errorf("accept Package RPC connection: %w", err)
		}
		tlsConnection, ok := connection.(*tls.Conn)
		if !ok {
			_ = connection.Close()
			return fmt.Errorf("Package RPC listener returned a non-TLS connection")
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
		go s.serveConnection(ctx, connection)
	}
}

func (s *Server) serveConnection(parent context.Context, connection net.Conn) {
	defer connection.Close()
	tlsConnection, ok := connection.(*tls.Conn)
	if !ok {
		return
	}
	certificates := tlsConnection.ConnectionState().PeerCertificates
	peerNodeID, err := nodeIDFromPeerCertificates(certificates)
	if err != nil {
		return
	}
	parent = context.WithValue(parent, peerNodeIDContextKey{}, peerNodeID)
	parent = context.WithValue(parent, peerCertificateContextKey{}, certificates[0])
	decoder := json.NewDecoder(io.LimitReader(connection, maxMessageBytes))
	var request protocol.Request
	if err := decoder.Decode(&request); err != nil {
		writeErrorResponse(connection, "invalid_request", err.Error(), "")
		return
	}
	if err := protocol.ValidateRequest(request); err != nil {
		writeErrorResponse(connection, "invalid_request", err.Error(), request.RequestID)
		return
	}
	if request.NodeID != "" && request.NodeID != s.nodeID {
		writeErrorResponse(connection, "node_mismatch", "Package request targets a different Node", request.RequestID)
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

func writeErrorResponse(writer io.Writer, code, message, requestID string) {
	_ = json.NewEncoder(writer).Encode(protocol.Response{
		Protocol:  protocol.PackageProtocolVersion,
		RequestID: requestID,
		OK:        false,
		Error:     &protocol.Error{Code: code, Message: message},
	})
}

func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.closeOnce.Do(func() { err = s.listener.Close() })
	return err
}

func Call(ctx context.Context, config ClientConfig, request protocol.Request) (protocol.Response, error) {
	if err := protocol.ValidateRequest(request); err != nil {
		return protocol.Response{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(config.Address) == "" {
		return protocol.Response{}, fmt.Errorf("RPC address is required")
	}
	if strings.TrimSpace(config.ExpectedServerNodeID) == "" {
		return protocol.Response{}, fmt.Errorf("expected RPC server Node ID is required")
	}
	tlsConfig, err := clientTLSConfig(config.TLSConfig, config.ExpectedServerNodeID)
	if err != nil {
		return protocol.Response{}, err
	}
	connection, err := (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", config.Address)
	if err != nil {
		return protocol.Response{}, fmt.Errorf("dial Package RPC: %w", err)
	}
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return protocol.Response{}, fmt.Errorf("send Package RPC request: %w", err)
	}
	var response protocol.Response
	if err := json.NewDecoder(io.LimitReader(connection, maxMessageBytes)).Decode(&response); err != nil {
		return protocol.Response{}, fmt.Errorf("read Package RPC response: %w", err)
	}
	if err := protocol.ValidateResponse(request, response); err != nil {
		return response, fmt.Errorf("invalid Package RPC response: %w", err)
	}
	return response, nil
}

func serverTLSConfig(input *tls.Config, allowed map[string]struct{}, verifyPeer PeerCertificateVerifier) (*tls.Config, error) {
	if input == nil {
		return nil, fmt.Errorf("RPC server TLS configuration is required")
	}
	if len(input.Certificates) == 0 {
		return nil, fmt.Errorf("RPC server TLS certificate is required")
	}
	if input.ClientCAs == nil && verifyPeer == nil {
		return nil, fmt.Errorf("RPC server client CA pool or peer verifier is required")
	}
	config := input.Clone()
	if config.MinVersion < tls.VersionTLS12 {
		config.MinVersion = tls.VersionTLS12
	}
	if config.ClientCAs == nil {
		config.ClientAuth = tls.RequireAnyClientCert
	} else {
		config.ClientAuth = tls.RequireAndVerifyClientCert
	}
	originalVerify := config.VerifyConnection
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if originalVerify != nil {
			if err := originalVerify(state); err != nil {
				return err
			}
		}
		peerNodeID, err := nodeIDFromPeerCertificates(state.PeerCertificates)
		if err != nil {
			return err
		}
		if _, ok := allowed[peerNodeID]; !ok {
			if len(allowed) > 0 {
				return fmt.Errorf("untrusted RPC peer Node ID %q", peerNodeID)
			}
		}
		if verifyPeer != nil {
			if err := verifyPeer(peerNodeID, state.PeerCertificates[0]); err != nil {
				return err
			}
		}
		return nil
	}
	return config, nil
}

func clientTLSConfig(input *tls.Config, expectedServerNodeID string) (*tls.Config, error) {
	if input == nil {
		return nil, fmt.Errorf("RPC client TLS configuration is required")
	}
	if len(input.Certificates) == 0 {
		return nil, fmt.Errorf("RPC client certificate is required")
	}
	if input.RootCAs == nil {
		return nil, fmt.Errorf("RPC server CA pool is required")
	}
	if input.InsecureSkipVerify {
		return nil, fmt.Errorf("RPC client cannot skip TLS verification")
	}
	config := input.Clone()
	if config.MinVersion < tls.VersionTLS12 {
		config.MinVersion = tls.VersionTLS12
	}
	originalVerify := config.VerifyConnection
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if originalVerify != nil {
			if err := originalVerify(state); err != nil {
				return err
			}
		}
		peerNodeID, err := nodeIDFromPeerCertificates(state.PeerCertificates)
		if err != nil {
			return err
		}
		if peerNodeID != strings.TrimSpace(expectedServerNodeID) {
			return fmt.Errorf("unexpected RPC server Node ID %q", peerNodeID)
		}
		return nil
	}
	return config, nil
}

func NodeIdentityURI(nodeID string) (*url.URL, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" || strings.ContainsAny(nodeID, "/\r\n") {
		return nil, fmt.Errorf("Node ID is required for an identity URI")
	}
	return &url.URL{Scheme: "xallet", Host: "node", Path: "/" + nodeID}, nil
}

func nodeIDFromPeerCertificates(certificates []*x509.Certificate) (string, error) {
	if len(certificates) == 0 {
		return "", fmt.Errorf("RPC peer certificate is missing")
	}
	return NodeIDFromCertificate(certificates[0])
}

// NodeIDFromCertificate reads the one Xallet Node identity URI bound into a
// peer certificate.
func NodeIDFromCertificate(certificate *x509.Certificate) (string, error) {
	if certificate == nil {
		return "", fmt.Errorf("RPC peer certificate is missing")
	}
	var nodeID string
	for _, uri := range certificate.URIs {
		if uri.Scheme != "xallet" || uri.Host != "node" {
			continue
		}
		candidate, err := url.PathUnescape(strings.TrimPrefix(uri.EscapedPath(), "/"))
		if err != nil || candidate == "" || strings.Contains(candidate, "/") {
			return "", fmt.Errorf("RPC peer certificate contains an invalid Xallet Node identity URI")
		}
		if nodeID != "" {
			return "", fmt.Errorf("RPC peer certificate contains multiple Xallet Node identity URIs")
		}
		nodeID = candidate
	}
	if nodeID != "" {
		return nodeID, nil
	}
	return "", fmt.Errorf("RPC peer certificate does not contain an xallet Node identity URI")
}
