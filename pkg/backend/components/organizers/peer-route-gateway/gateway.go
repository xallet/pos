// Package peerroutegateway owns local peer-route listeners and forwarding.
// Route authority, trust, signing keys, and durable state stay in xalletd.
package peerroutegateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretdeliveryprotocol "github.com/xallet/xallet/protocol/secretdelivery"
	"github.com/xallet/xallet/sdk/hostpermit"
	"github.com/xallet/xallet/sdk/networktarget"
	peerroutefacade "github.com/xallet/xallet/sdk/peerroutefacade"
	secretdelivery "github.com/xallet/xallet/sdk/secretdelivery"
)

const (
	DefaultPackageID      = "xallet.io/peer-route-gateway"
	DefaultPackageVersion = "0.1.0"
)

type ListenFunc func(network, address string) (net.Listener, error)

type Config struct {
	PackageID string
	Version   string
	Listen    ListenFunc
	Secrets   secretdelivery.Resolver
	Facade    peerroutefacade.Planner
	Transport http.RoundTripper
	Now       func() time.Time
}

type Handler struct {
	config Config
	mu     sync.RWMutex
	routes map[string]*routeRuntime
}

type routeRuntime struct {
	leaseID       string
	hostname      string
	token         string
	listener      net.Listener
	server        *http.Server
	activation    pluginprotocol.Request
	facade        peerroutefacade.Planner
	transport     http.RoundTripper
	now           func() time.Time
	connectionsMu sync.Mutex
	connections   map[net.Conn]struct{}
}

func NewHandler(config Config) *Handler {
	if strings.TrimSpace(config.PackageID) == "" {
		config.PackageID = DefaultPackageID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPackageVersion
	}
	if config.Listen == nil {
		config.Listen = net.Listen
	}
	if config.Transport == nil {
		if defaults, ok := http.DefaultTransport.(*http.Transport); ok {
			direct := defaults.Clone()
			direct.Proxy = nil
			config.Transport = direct
		} else {
			config.Transport = http.DefaultTransport
		}
	}
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Handler{config: config, routes: map[string]*routeRuntime{}}
}

func (handler *Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return handler.HandleContext(context.Background(), request)
}

func (handler *Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, handler.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), handler.config.PackageID) {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route Organizer cannot handle this Package identity"))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route gateway supports Organizer operations only"))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "peer-route Organizer is ready"})
	case pluginprotocol.OperationApply:
		return handler.bind(ctx, request)
	case pluginprotocol.OperationRemove:
		return handler.remove(request)
	case pluginprotocol.OperationObserve:
		return handler.observe(request)
	default:
		return pluginprotocol.ErrorResponse(request, errors.New("unsupported peer-route Organizer operation"))
	}
}

func (handler *Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: handler.config.PackageID, Version: handler.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{peerroute.Capability},
		Permissions:  []string{"network:listen", "network:connect"},
		SecretRefs: []packageprotocol.SecretReference{{
			Name: secretdeliveryprotocol.ReferenceName, Capability: secretdeliveryprotocol.Capability,
		}},
		Requires: []pluginprotocol.Requirement{
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityNetworkListen), Role: "organizer"},
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityNetworkConnect), Role: "organizer"},
		},
	}
}

func (handler *Handler) bind(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request)
	if err != nil || input.Operation != peerroute.OperationBind {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route bind request is invalid"))
	}
	if err := authorize(request, input); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if !declaresSecretDelivery(request.SecretRefs) {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route bind requires the declared secret-delivery reference"))
	}
	if handler.config.Secrets == nil || handler.config.Facade == nil {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route private services are unavailable"))
	}
	if err := hostpermit.Validate(request, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &hostprotocol.NetworkIntent{
			Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 0, Scope: hostprotocol.NetworkScopePeerRoute,
		}
	}, handler.config.Now().UTC()); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route listener Host permit is invalid"))
	}
	token, err := handler.config.Secrets.Resolve(ctx, input.SecretDeliveries[0])
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route credential delivery failed"))
	}
	if token == "" || len(token) > 4096 || strings.ContainsAny(token, "\x00\r\n") {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route credential is invalid"))
	}
	handler.stop(input.LeaseID)
	listener, err := handler.config.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route listener could not start"))
	}
	port, err := listenerPort(listener)
	if err != nil {
		_ = listener.Close()
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route listener address is invalid"))
	}
	route := &routeRuntime{
		leaseID: input.LeaseID, hostname: input.Hostname, token: token, listener: listener,
		activation: request, facade: handler.config.Facade, transport: handler.config.Transport, now: handler.config.Now,
		connections: map[net.Conn]struct{}{},
	}
	route.server = &http.Server{Handler: route, ReadHeaderTimeout: 10 * time.Second, ConnState: route.trackConnection}
	handler.mu.Lock()
	handler.routes[input.LeaseID] = route
	handler.mu.Unlock()
	go func() { _ = route.server.Serve(listener) }()
	response := peerroute.NewResponse(input)
	response.Running = true
	response.Port = port
	response.Message = "peer-route listener active"
	return packageResponse(request, response, "active")
}

func (handler *Handler) remove(request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request)
	if err != nil || input.Operation != peerroute.OperationStop {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route stop request is invalid"))
	}
	if err := authorize(request, input); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if input.LeaseID == "" {
		handler.stopAll()
	} else {
		handler.stop(input.LeaseID)
	}
	response := peerroute.NewResponse(input)
	response.Message = "peer-route listener stopped"
	return packageResponse(request, response, "stopped")
}

func (handler *Handler) observe(request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request)
	if err != nil || input.Operation != peerroute.OperationObserve {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route observation request is invalid"))
	}
	if err := authorize(request, input); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	response := peerroute.NewResponse(input)
	handler.mu.RLock()
	route := handler.routes[input.LeaseID]
	handler.mu.RUnlock()
	if route != nil {
		response.Running = true
		response.Port, _ = listenerPort(route.listener)
	}
	return packageResponse(request, response, "observed")
}

func authorize(request pluginprotocol.Request, input peerroute.Request) error {
	if request.Authorization == nil || !request.Authorization.AllowsAction() || !request.Authorization.AllowsCapability(peerroute.Capability) {
		return errors.New("peer-route Organizer is not authorized for this lease")
	}
	if input.PocketID != "" && input.PocketID != request.PocketID {
		return errors.New("peer-route request does not match the authorized Pocket")
	}
	if input.ItemID != "" && input.ItemID != request.ItemID {
		return errors.New("peer-route request does not match the authorized Item")
	}
	return nil
}

func decodeRequest(request pluginprotocol.Request) (peerroute.Request, error) {
	decoder := json.NewDecoder(bytes.NewReader(request.Intent))
	decoder.DisallowUnknownFields()
	var input peerroute.Request
	if err := decoder.Decode(&input); err != nil {
		return peerroute.Request{}, err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return peerroute.Request{}, errors.New("peer-route request contains trailing data")
	}
	return input, input.Validate()
}

func packageResponse(request pluginprotocol.Request, response peerroute.Response, status string) pluginprotocol.Response {
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("peer-route response could not be encoded"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: status, Message: response.Message, Payload: payload})
}

func declaresSecretDelivery(references []packageprotocol.SecretReference) bool {
	for _, reference := range references {
		if reference.Name == secretdeliveryprotocol.ReferenceName && reference.Capability == secretdeliveryprotocol.Capability {
			return true
		}
	}
	return false
}

func (handler *Handler) stop(leaseID string) {
	handler.mu.Lock()
	route := handler.routes[leaseID]
	delete(handler.routes, leaseID)
	handler.mu.Unlock()
	if route != nil {
		route.close()
	}
}

func (handler *Handler) stopAll() {
	handler.mu.Lock()
	routes := make([]*routeRuntime, 0, len(handler.routes))
	for _, route := range handler.routes {
		routes = append(routes, route)
	}
	handler.routes = map[string]*routeRuntime{}
	handler.mu.Unlock()
	for _, route := range routes {
		route.close()
	}
}

func listenerPort(listener net.Listener) (int, error) {
	if listener == nil {
		return 0, errors.New("listener is unavailable")
	}
	_, rawPort, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		return 0, err
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("listener port is invalid")
	}
	return port, nil
}

func (route *routeRuntime) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if request.Method == http.MethodConnect {
		http.Error(response, "CONNECT is not supported by the peer-route gateway", http.StatusMethodNotAllowed)
		return
	}
	username, token, ok := request.BasicAuth()
	if !ok || username != "xallet" || subtle.ConstantTimeCompare([]byte(token), []byte(route.token)) != 1 {
		response.Header().Set("WWW-Authenticate", `Basic realm="Xallet route"`)
		http.Error(response, "Xallet peer-route credential is required", http.StatusUnauthorized)
		return
	}
	proxy := &httputil.ReverseProxy{
		Director: func(outgoing *http.Request) {
			outgoing.URL.Scheme = "http"
			outgoing.URL.Host = "xallet-peer-route.invalid"
			outgoing.Host = ""
			stripPrivateHeaders(outgoing.Header)
		},
		Transport: peerRouteTransport{route: route},
		ErrorHandler: func(writer http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(writer, "peer route unavailable", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(response, request)
}

func (route *routeRuntime) trackConnection(connection net.Conn, state http.ConnState) {
	if route == nil || connection == nil {
		return
	}
	route.connectionsMu.Lock()
	switch state {
	case http.StateNew, http.StateActive, http.StateIdle, http.StateHijacked:
		route.connections[connection] = struct{}{}
	case http.StateClosed:
		delete(route.connections, connection)
	}
	route.connectionsMu.Unlock()
}

func (route *routeRuntime) close() {
	if route == nil {
		return
	}
	_ = route.server.Close()
	route.connectionsMu.Lock()
	connections := make([]net.Conn, 0, len(route.connections))
	for connection := range route.connections {
		connections = append(connections, connection)
	}
	route.connections = map[net.Conn]struct{}{}
	route.connectionsMu.Unlock()
	for _, connection := range connections {
		_ = connection.Close()
	}
}

type peerRouteTransport struct {
	route *routeRuntime
}

func (transport peerRouteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if transport.route == nil || transport.route.facade == nil || transport.route.transport == nil {
		return nil, errors.New("peer-route transport is unavailable")
	}
	body, err := readBoundedBody(request.Body)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(body)
	plan, err := transport.route.facade.Forward(request.Context(), transport.route.leaseID, request.Method, request.URL.RequestURI(), digest)
	if err != nil {
		return nil, err
	}
	intent, err := networktarget.ConnectIntent(plan.TargetURL)
	if err != nil || intent.Protocol != "https" {
		return nil, errors.New("peer-route facade returned an invalid target")
	}
	permitted := transport.route.activation
	permitted.HostDecisions = []hostprotocol.EnforcementDecision{plan.HostDecision}
	if err := hostpermit.Validate(permitted, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &intent
	}, transport.route.now().UTC()); err != nil {
		return nil, errors.New("peer-route upstream Host permit is invalid")
	}
	target, err := urlWithoutCredentials(plan.TargetURL)
	if err != nil {
		return nil, err
	}
	request.URL = target
	request.Host = ""
	request.RequestURI = ""
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	stripPrivateHeaders(request.Header)
	request.Header.Set("X-Xallet-Peer-Source", plan.Signing.SourceNodeID)
	request.Header.Set("X-Xallet-Peer-Route", plan.Signing.RouteLeaseID)
	request.Header.Set("X-Xallet-Peer-Timestamp", plan.Signing.Timestamp.UTC().Format(time.RFC3339Nano))
	request.Header.Set("X-Xallet-Peer-Signature", plan.Signing.Signature)
	return transport.route.transport.RoundTrip(request)
}

func readBoundedBody(body io.ReadCloser) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	defer body.Close()
	value, err := io.ReadAll(io.LimitReader(body, peerroute.MaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(value) > peerroute.MaxBodyBytes {
		return nil, errors.New("peer-route request body is too large")
	}
	return value, nil
}

func stripPrivateHeaders(header http.Header) {
	header.Del("Authorization")
	header.Del("Proxy-Authorization")
	for _, key := range []string{"X-Xallet-Peer-Signature", "X-Xallet-Peer-Source", "X-Xallet-Peer-Timestamp", "X-Xallet-Peer-Route"} {
		header.Del(key)
	}
}

func urlWithoutCredentials(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, fmt.Errorf("peer-route target is invalid")
	}
	return parsed, nil
}
