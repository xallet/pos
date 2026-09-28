// Package applicationgateway owns the native listener and private TCP proxy
// mechanics for declared Xallet application routes. It has no access to the
// kernel database, provider implementation, or durable route authority.
package applicationgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gateprotocol "github.com/xallet/xallet/protocol/gateway"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/hostpermit"
)

const (
	DefaultPluginID      = "xallet.io/application-gateway"
	DefaultPluginVersion = "0.1.0"
	maxApplicationEvents = 512
)

type ListenFunc func(network, address string) (net.Listener, error)
type DialFunc func(context.Context, string, string) (net.Conn, error)

type Config struct {
	PluginID string
	Version  string
	Listen   ListenFunc
	Dial     DialFunc
	Now      func() time.Time
}

type Handler struct {
	config       Config
	mu           sync.RWMutex
	applications map[string]*applicationRuntime
}

type applicationRuntime struct {
	id     string
	routes map[string]*routeRuntime

	eventsMu  sync.Mutex
	events    []gateprotocol.Event
	nextEvent uint64
}

type routeRuntime struct {
	application  *applicationRuntime
	definition   gateprotocol.Route
	listener     net.Listener
	upstreams    []string
	next         atomic.Uint64
	connections  atomic.Uint64
	dialFailures atomic.Uint64
	rejected     atomic.Uint64
	active       atomic.Bool

	permitMu   sync.RWMutex
	activation *pluginprotocol.Request
}

func NewHandler(config Config) *Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.Listen == nil {
		config.Listen = net.Listen
	}
	if config.Dial == nil {
		dialer := &net.Dialer{Timeout: 2 * time.Second}
		config.Dial = dialer.DialContext
	}
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Handler{config: config, applications: map[string]*applicationRuntime{}}
}

func (h *Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

func (h *Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway Organizer cannot handle this Package identity"))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway supports Organizer operations only"))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "application gateway Organizer is ready"})
	case pluginprotocol.OperationApply:
		return h.apply(ctx, request)
	case pluginprotocol.OperationRemove:
		return h.remove(request)
	case pluginprotocol.OperationObserve:
		return h.observe(request)
	default:
		return pluginprotocol.ErrorResponse(request, errors.New("unsupported application gateway Organizer operation"))
	}
}

func (h *Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceReconciliation, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"gateway.application"},
		Permissions:  []string{"network:listen", "network:connect"},
		Requires: []pluginprotocol.Requirement{
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityNetworkListen), Role: "organizer"},
			{PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityNetworkConnect), Role: "organizer"},
		},
	}
}

func (h *Handler) apply(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway request is invalid"))
	}
	if err := h.authorize(request, input); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	switch input.Operation {
	case gateprotocol.OperationPrepare:
		response, err := h.prepare(request, input)
		if err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		return gatewayResponse(request, response, "prepared")
	case gateprotocol.OperationActivate:
		response, err := h.activate(ctx, request, input)
		if err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		return gatewayResponse(request, response, "active")
	default:
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway apply request has an unsupported operation"))
	}
}

func (h *Handler) remove(request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request)
	if err != nil || input.Operation != gateprotocol.OperationStop {
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway remove request is invalid"))
	}
	if err := h.authorize(request, input); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if input.ApplicationID == "" {
		h.stopAll()
	} else {
		h.stop(input.ApplicationID)
	}
	return gatewayResponse(request, gateprotocol.Response{Protocol: gateprotocol.Version, RequestID: input.RequestID, OK: true, Message: "application gateway stopped"}, "stopped")
}

func (h *Handler) observe(request pluginprotocol.Request) pluginprotocol.Response {
	input, err := decodeRequest(request)
	if err != nil || input.Operation != gateprotocol.OperationObserve {
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway observation request is invalid"))
	}
	if err := h.authorize(request, input); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	application := h.application(input.ApplicationID)
	response := gateprotocol.Response{Protocol: gateprotocol.Version, RequestID: input.RequestID, OK: true}
	if application == nil {
		return gatewayResponse(request, response, "not running")
	}
	response.Running = application.running()
	response.Routes = application.statuses()
	response.Events, response.NextEventSequence = application.eventsAfter(input.AfterEventSequence)
	return gatewayResponse(request, response, "observed")
}

func (h *Handler) authorize(request pluginprotocol.Request, input gateprotocol.Request) error {
	if request.Authorization == nil || !request.Authorization.AllowsAction() || !request.Authorization.AllowsCapability("gateway.application") {
		return errors.New("application gateway Organizer is not authorized for this route")
	}
	if input.ApplicationID != "" && input.ApplicationID != request.PocketID {
		return errors.New("application gateway request does not match the authorized Pocket")
	}
	return nil
}

func (h *Handler) prepare(request pluginprotocol.Request, input gateprotocol.Request) (gateprotocol.Response, error) {
	h.stop(input.ApplicationID)
	routes := append([]gateprotocol.Route(nil), input.Routes...)
	sort.Slice(routes, func(i, j int) bool { return routeKey(routes[i]) < routeKey(routes[j]) })
	allocated, err := requestedPorts(routes)
	if err != nil {
		return gateprotocol.Response{}, err
	}
	application := &applicationRuntime{id: input.ApplicationID, routes: map[string]*routeRuntime{}}
	for _, definition := range routes {
		listenerPort := definition.GatewayPort
		if listenerPort == 0 {
			listenerPort = definition.RequestedPort
		}
		if err := h.validateListenerPermit(request, "0.0.0.0", listenerPort); err != nil {
			closeApplication(application)
			return gateprotocol.Response{}, errors.New("application gateway listener Host permit is invalid")
		}
		listener, err := h.config.Listen("tcp", net.JoinHostPort("0.0.0.0", strconv.Itoa(listenerPort)))
		if err != nil {
			closeApplication(application)
			return gateprotocol.Response{}, fmt.Errorf("listen for application route %s: %w", routeKey(definition), err)
		}
		gatewayPort, err := listenerPortOf(listener)
		if err != nil {
			_ = listener.Close()
			closeApplication(application)
			return gateprotocol.Response{}, err
		}
		if allocated[gatewayPort] && gatewayPort != listenerPort {
			_ = listener.Close()
			closeApplication(application)
			return gateprotocol.Response{}, errors.New("application gateway allocated a duplicate listener port")
		}
		allocated[gatewayPort] = true
		definition.GatewayPort = gatewayPort
		backendPorts := append([]int(nil), definition.BackendPorts...)
		if len(backendPorts) != definition.Replicas {
			backendPorts = make([]int, definition.Replicas)
		}
		for index := range backendPorts {
			if backendPorts[index] > 0 {
				allocated[backendPorts[index]] = true
				continue
			}
			if err := h.validateListenerPermit(request, "127.0.0.1", 0); err != nil {
				_ = listener.Close()
				closeApplication(application)
				return gateprotocol.Response{}, errors.New("application gateway backend allocation Host permit is invalid")
			}
			port, err := h.availableBackendPort(allocated)
			if err != nil {
				_ = listener.Close()
				closeApplication(application)
				return gateprotocol.Response{}, fmt.Errorf("allocate application route backend %s: %w", routeKey(definition), err)
			}
			backendPorts[index] = port
			allocated[port] = true
		}
		definition.BackendPorts = backendPorts
		route := &routeRuntime{application: application, definition: definition, listener: listener}
		for _, port := range backendPorts {
			route.upstreams = append(route.upstreams, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		}
		application.routes[routeKey(definition)] = route
	}
	h.mu.Lock()
	h.applications[input.ApplicationID] = application
	h.mu.Unlock()
	return gateprotocol.Response{Protocol: gateprotocol.Version, RequestID: input.RequestID, OK: true, Routes: application.statuses(), Message: "application gateway prepared"}, nil
}

func (h *Handler) activate(_ context.Context, request pluginprotocol.Request, input gateprotocol.Request) (gateprotocol.Response, error) {
	application := h.application(input.ApplicationID)
	if application == nil {
		return gateprotocol.Response{}, errors.New("application gateway route is not prepared")
	}
	for _, definition := range input.Routes {
		route := application.routes[routeKey(definition)]
		if route == nil || !sameRoute(route.definition, definition) {
			return gateprotocol.Response{}, errors.New("application gateway activation does not match the prepared routes")
		}
		for _, port := range definition.BackendPorts {
			if err := h.validateConnectPermit(request, port); err != nil {
				return gateprotocol.Response{}, errors.New("application gateway upstream Host permit is invalid")
			}
		}
	}
	for _, definition := range input.Routes {
		route := application.routes[routeKey(definition)]
		route.setActivationRequest(request)
		if route.active.CompareAndSwap(false, true) {
			go h.serveRoute(route)
		}
	}
	return gateprotocol.Response{Protocol: gateprotocol.Version, RequestID: input.RequestID, OK: true, Running: true, Routes: application.statuses(), Message: "application gateway active"}, nil
}

func (h *Handler) validateListenerPermit(request pluginprotocol.Request, host string, port int) error {
	return hostpermit.Validate(request, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: host, Port: port, Scope: hostprotocol.NetworkScopeApplication}
	}, h.config.Now().UTC())
}

func (h *Handler) validateConnectPermit(request pluginprotocol.Request, port int) error {
	return hostpermit.Validate(request, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &hostprotocol.NetworkIntent{Operation: "connect", Protocol: "tcp", Host: "127.0.0.1", Port: port}
	}, h.config.Now().UTC())
}

func (h *Handler) availableBackendPort(allocated map[int]bool) (int, error) {
	for range 20 {
		listener, err := h.config.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		port, portErr := listenerPortOf(listener)
		_ = listener.Close()
		if portErr != nil {
			return 0, portErr
		}
		if !allocated[port] {
			return port, nil
		}
	}
	return 0, errors.New("could not allocate a unique application backend port")
}

func (h *Handler) serveRoute(route *routeRuntime) {
	for {
		connection, err := route.listener.Accept()
		if err != nil {
			return
		}
		if !sourceAllowed(route.definition.Visibility, connection.RemoteAddr()) {
			route.rejected.Add(1)
			route.application.recordEvent(h.config.Now(), "APPLICATION_GATEWAY_CONNECTION_REJECTED", route)
			_ = connection.Close()
			continue
		}
		route.connections.Add(1)
		route.application.recordEvent(h.config.Now(), "APPLICATION_GATEWAY_CONNECTION_ACCEPTED", route)
		go h.forwardConnection(route, connection)
	}
}

func (h *Handler) forwardConnection(route *routeRuntime, downstream net.Conn) {
	defer downstream.Close()
	if len(route.upstreams) == 0 {
		return
	}
	request, found := route.currentActivationRequest()
	if !found {
		route.dialFailures.Add(1)
		route.application.recordEvent(h.config.Now(), "APPLICATION_GATEWAY_UPSTREAM_DENIED", route)
		return
	}
	start := int(route.next.Add(1)-1) % len(route.upstreams)
	var upstream net.Conn
	for offset := range route.upstreams {
		candidate := route.upstreams[(start+offset)%len(route.upstreams)]
		_, portText, splitErr := net.SplitHostPort(candidate)
		port, portErr := strconv.Atoi(portText)
		if splitErr != nil || portErr != nil || h.validateConnectPermit(request, port) != nil {
			route.dialFailures.Add(1)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		connection, err := h.config.Dial(ctx, "tcp", candidate)
		cancel()
		if err == nil {
			upstream = connection
			route.application.recordEvent(h.config.Now(), "APPLICATION_GATEWAY_CONNECTION_FORWARDED", route)
			break
		}
		route.dialFailures.Add(1)
	}
	if upstream == nil {
		route.application.recordEvent(h.config.Now(), "APPLICATION_GATEWAY_UPSTREAM_UNAVAILABLE", route)
		return
	}
	defer upstream.Close()
	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(upstream, downstream)
		if writer, ok := upstream.(*net.TCPConn); ok {
			_ = writer.CloseWrite()
		}
		done <- struct{}{}
	}()
	_, _ = io.Copy(downstream, upstream)
	<-done
}

func (h *Handler) application(id string) *applicationRuntime {
	h.mu.RLock()
	application := h.applications[id]
	h.mu.RUnlock()
	return application
}

func (h *Handler) stop(id string) {
	h.mu.Lock()
	application := h.applications[id]
	delete(h.applications, id)
	h.mu.Unlock()
	closeApplication(application)
}

func (h *Handler) stopAll() {
	h.mu.Lock()
	applications := h.applications
	h.applications = map[string]*applicationRuntime{}
	h.mu.Unlock()
	for _, application := range applications {
		closeApplication(application)
	}
}

func closeApplication(application *applicationRuntime) {
	if application == nil {
		return
	}
	for _, route := range application.routes {
		_ = route.listener.Close()
	}
}

func (application *applicationRuntime) running() bool {
	if application == nil || len(application.routes) == 0 {
		return false
	}
	for _, route := range application.routes {
		if !route.active.Load() {
			return false
		}
	}
	return true
}

func (application *applicationRuntime) statuses() []gateprotocol.RouteStatus {
	if application == nil {
		return nil
	}
	keys := make([]string, 0, len(application.routes))
	for key := range application.routes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]gateprotocol.RouteStatus, 0, len(keys))
	for _, key := range keys {
		route := application.routes[key]
		result = append(result, gateprotocol.RouteStatus{
			ServiceID: route.definition.ServiceID, Endpoint: route.definition.Endpoint,
			GatewayPort: route.definition.GatewayPort, BackendPorts: append([]int(nil), route.definition.BackendPorts...),
			Connections: route.connections.Load(), DialFailures: route.dialFailures.Load(), Rejected: route.rejected.Load(),
		})
	}
	return result
}

func (application *applicationRuntime) recordEvent(now time.Time, kind string, route *routeRuntime) {
	if application == nil || route == nil {
		return
	}
	application.eventsMu.Lock()
	defer application.eventsMu.Unlock()
	application.nextEvent++
	event := gateprotocol.Event{
		Sequence: application.nextEvent, Kind: kind, ApplicationID: application.id,
		ServiceID: route.definition.ServiceID, Endpoint: route.definition.Endpoint,
		Visibility: route.definition.Visibility, OccurredAt: now.UTC(),
	}
	application.events = append(application.events, event)
	if len(application.events) > maxApplicationEvents {
		application.events = append([]gateprotocol.Event(nil), application.events[len(application.events)-maxApplicationEvents:]...)
	}
}

func (application *applicationRuntime) eventsAfter(sequence uint64) ([]gateprotocol.Event, uint64) {
	if application == nil {
		return nil, 0
	}
	application.eventsMu.Lock()
	defer application.eventsMu.Unlock()
	result := make([]gateprotocol.Event, 0)
	for _, event := range application.events {
		if event.Sequence > sequence {
			result = append(result, event)
			if len(result) == 256 {
				break
			}
		}
	}
	next := sequence
	if len(result) > 0 {
		next = result[len(result)-1].Sequence
	}
	return result, next
}

func (route *routeRuntime) setActivationRequest(request pluginprotocol.Request) {
	value := clonePluginRequest(request)
	route.permitMu.Lock()
	route.activation = &value
	route.permitMu.Unlock()
}

func (route *routeRuntime) currentActivationRequest() (pluginprotocol.Request, bool) {
	route.permitMu.RLock()
	defer route.permitMu.RUnlock()
	if route.activation == nil {
		return pluginprotocol.Request{}, false
	}
	return clonePluginRequest(*route.activation), true
}

func decodeRequest(request pluginprotocol.Request) (gateprotocol.Request, error) {
	var input gateprotocol.Request
	decoder := json.NewDecoder(strings.NewReader(string(request.Intent)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return gateprotocol.Request{}, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return gateprotocol.Request{}, errors.New("gateway request has trailing data")
	}
	if err := input.Validate(); err != nil {
		return gateprotocol.Request{}, err
	}
	return input, nil
}

func gatewayResponse(request pluginprotocol.Request, response gateprotocol.Response, status string) pluginprotocol.Response {
	input, err := decodeRequest(request)
	if err != nil || response.Validate(input) != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway response is invalid"))
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("application gateway response could not be encoded"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: status, Message: response.Message, Payload: payload})
}

func requestedPorts(routes []gateprotocol.Route) (map[int]bool, error) {
	allocated := map[int]bool{}
	reserve := func(port int) error {
		if port == 0 {
			return nil
		}
		if allocated[port] {
			return errors.New("application gateway route ports must be unique")
		}
		allocated[port] = true
		return nil
	}
	for _, route := range routes {
		port := route.GatewayPort
		if port == 0 {
			port = route.RequestedPort
		}
		if err := reserve(port); err != nil {
			return nil, err
		}
		for _, backendPort := range route.BackendPorts {
			if err := reserve(backendPort); err != nil {
				return nil, err
			}
		}
	}
	return allocated, nil
}

func listenerPortOf(listener net.Listener) (int, error) {
	if listener == nil {
		return 0, errors.New("application gateway listener is unavailable")
	}
	_, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		return 0, errors.New("application gateway listener did not expose a TCP port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("application gateway listener did not expose a valid TCP port")
	}
	return port, nil
}

func sourceAllowed(visibility string, address net.Addr) bool {
	if visibility != "application" && visibility != "" {
		return true
	}
	host, _, err := net.SplitHostPort(address.String())
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func sameRoute(left, right gateprotocol.Route) bool {
	if left.ServiceID != right.ServiceID || left.Endpoint != right.Endpoint || left.Protocol != right.Protocol ||
		left.Visibility != right.Visibility || left.RequestedPort != right.RequestedPort || left.GatewayPort != right.GatewayPort || left.Replicas != right.Replicas ||
		len(left.BackendPorts) != len(right.BackendPorts) {
		return false
	}
	for index := range left.BackendPorts {
		if left.BackendPorts[index] != right.BackendPorts[index] {
			return false
		}
	}
	return true
}

func clonePluginRequest(value pluginprotocol.Request) pluginprotocol.Request {
	cloned := value
	cloned.CapabilityContext = append([]string(nil), value.CapabilityContext...)
	cloned.HostDecisions = append([]hostprotocol.EnforcementDecision(nil), value.HostDecisions...)
	if value.Authorization != nil {
		authorization := *value.Authorization
		authorization.CapabilityContext = append([]string(nil), value.Authorization.CapabilityContext...)
		cloned.Authorization = &authorization
	}
	return cloned
}

func routeKey(route gateprotocol.Route) string {
	return route.ServiceID + "\x00" + route.Endpoint
}
