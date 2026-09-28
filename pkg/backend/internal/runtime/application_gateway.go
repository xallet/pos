package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type PocketGateway struct {
	mu           sync.RWMutex
	applications map[string]*applicationGatewayRuntime
	listen       func(string, string) (net.Listener, error)
	dial         func(context.Context, string, string) (net.Conn, error)
	audit        func(PocketGatewayAuditEvent)
}

type applicationGatewayRuntime struct {
	routes map[string]*applicationGatewayRoute
}

type applicationGatewayRoute struct {
	applicationID string
	serviceID     string
	endpoint      string
	visibility    string
	listener      net.Listener
	upstreams     []string
	next          atomic.Uint64
	connections   atomic.Uint64
	dialFailures  atomic.Uint64
	rejected      atomic.Uint64
}

type PocketGatewayRouteStats struct {
	Connections  uint64 `json:"connections"`
	DialFailures uint64 `json:"dialFailures"`
	Rejected     uint64 `json:"rejected"`
}

type PocketGatewayAuditEvent struct {
	Kind          string
	ApplicationID string
	ServiceID     string
	Endpoint      string
	Visibility    string
	OccurredAt    time.Time
}

type PocketGatewayRouteView struct {
	PlannedRoute
	Stats PocketGatewayRouteStats `json:"stats"`
}

func NewPocketGateway() *PocketGateway {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	return &PocketGateway{
		applications: map[string]*applicationGatewayRuntime{},
		listen:       net.Listen,
		dial:         dialer.DialContext,
	}
}

func (g *PocketGateway) SetAuditSink(sink func(PocketGatewayAuditEvent)) {
	g.mu.Lock()
	g.audit = sink
	g.mu.Unlock()
}

func (g *PocketGateway) Prepare(plan PocketPlan) (PocketPlan, error) {
	g.Stop(plan.PocketID)
	if len(plan.Routes) == 0 {
		return plan, nil
	}
	type targetSpec struct {
		service      string
		endpoint     string
		requested    int
		replicaCount int
		gatewayPort  int
		backendPorts []int
	}
	targets := map[string]targetSpec{}
	replicas := map[string]int{}
	for _, service := range plan.Items {
		replicas[service.ItemID] = service.Replicas
	}
	for _, route := range plan.Routes {
		key := applicationGatewayTargetKey(route.ToService, route.Endpoint)
		targets[key] = targetSpec{
			service: route.ToService, endpoint: route.Endpoint,
			requested: route.RequestedPort, replicaCount: replicas[route.ToService],
			gatewayPort: route.GatewayPort, backendPorts: append([]int(nil), route.BackendPorts...),
		}
	}
	keys := make([]string, 0, len(targets))
	for key := range targets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	runtime := &applicationGatewayRuntime{routes: map[string]*applicationGatewayRoute{}}
	allocated := map[int]bool{}
	for _, key := range keys {
		target := targets[key]
		listenPort := target.gatewayPort
		if listenPort == 0 {
			listenPort = target.requested
		}
		address := "0.0.0.0:" + strconv.Itoa(listenPort)
		listener, err := g.listen("tcp", address)
		if err != nil {
			closeApplicationGatewayRuntime(runtime)
			return PocketPlan{}, fmt.Errorf("listen for Xallet route %s.%s: %w", target.service, target.endpoint, err)
		}
		gatewayPort := listener.Addr().(*net.TCPAddr).Port
		allocated[gatewayPort] = true
		backendPorts := append([]int(nil), target.backendPorts...)
		if len(backendPorts) != target.replicaCount {
			backendPorts = make([]int, target.replicaCount)
		}
		for index := range backendPorts {
			if backendPorts[index] > 0 {
				allocated[backendPorts[index]] = true
				continue
			}
			port, err := availableApplicationGatewayPort(allocated)
			if err != nil {
				_ = listener.Close()
				closeApplicationGatewayRuntime(runtime)
				return PocketPlan{}, fmt.Errorf("allocate backend for Xallet route %s.%s: %w", target.service, target.endpoint, err)
			}
			backendPorts[index] = port
			allocated[port] = true
		}
		visibility := "application"
		for _, route := range plan.Routes {
			if applicationGatewayTargetKey(route.ToService, route.Endpoint) == key {
				visibility = route.Visibility
				break
			}
		}
		routeRuntime := &applicationGatewayRoute{
			applicationID: plan.PocketID, serviceID: target.service,
			endpoint: target.endpoint, visibility: visibility, listener: listener,
		}
		for _, port := range backendPorts {
			routeRuntime.upstreams = append(routeRuntime.upstreams, "127.0.0.1:"+strconv.Itoa(port))
		}
		runtime.routes[key] = routeRuntime
		go g.serveRoute(routeRuntime)
		for index := range plan.Routes {
			if applicationGatewayTargetKey(plan.Routes[index].ToService, plan.Routes[index].Endpoint) != key {
				continue
			}
			plan.Routes[index].GatewayPort = gatewayPort
			plan.Routes[index].BackendPorts = append([]int(nil), backendPorts...)
			plan.Routes[index].URL = fmt.Sprintf("%s://%s:%d", plan.Routes[index].Protocol, plan.Routes[index].Hostname, gatewayPort)
		}
	}
	g.mu.Lock()
	g.applications[plan.PocketID] = runtime
	g.mu.Unlock()
	return plan, nil
}

func (g *PocketGateway) Endpoints(
	applicationID, serviceID string,
	replica int,
	endpoints map[string]EndpointSpec,
) map[string]EndpointSpec {
	resolved := cloneEndpointSpecs(endpoints)
	g.mu.RLock()
	runtime := g.applications[applicationID]
	g.mu.RUnlock()
	if runtime == nil {
		return resolved
	}
	for endpointName, endpoint := range resolved {
		route := runtime.routes[applicationGatewayTargetKey(serviceID, endpointName)]
		if route == nil || replica < 1 || replica > len(route.upstreams) {
			continue
		}
		_, portText, err := net.SplitHostPort(route.upstreams[replica-1])
		if err != nil {
			continue
		}
		port, _ := strconv.Atoi(portText)
		endpoint.Published = port
		endpoint.Visibility = "private"
		resolved[endpointName] = endpoint
	}
	return resolved
}

func (g *PocketGateway) Stop(applicationID string) {
	g.mu.Lock()
	runtime := g.applications[applicationID]
	delete(g.applications, applicationID)
	g.mu.Unlock()
	closeApplicationGatewayRuntime(runtime)
}

// Close stops every direct development gateway listener. Explicit runtime
// compositions use the selected Organizer Package instead; this method lets a
// controller replace the development fallback without leaking listeners.
func (g *PocketGateway) Close() {
	g.mu.Lock()
	applications := g.applications
	g.applications = map[string]*applicationGatewayRuntime{}
	g.mu.Unlock()
	for _, runtime := range applications {
		closeApplicationGatewayRuntime(runtime)
	}
}

func (g *PocketGateway) Has(applicationID string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.applications[applicationID] != nil
}

func (g *PocketGateway) Stats(applicationID, serviceID, endpoint string) PocketGatewayRouteStats {
	g.mu.RLock()
	runtime := g.applications[applicationID]
	g.mu.RUnlock()
	if runtime == nil {
		return PocketGatewayRouteStats{}
	}
	route := runtime.routes[applicationGatewayTargetKey(serviceID, endpoint)]
	if route == nil {
		return PocketGatewayRouteStats{}
	}
	return PocketGatewayRouteStats{
		Connections: route.connections.Load(), DialFailures: route.dialFailures.Load(), Rejected: route.rejected.Load(),
	}
}

func (g *PocketGateway) serveRoute(route *applicationGatewayRoute) {
	for {
		connection, err := route.listener.Accept()
		if err != nil {
			return
		}
		if !applicationGatewaySourceAllowed(route.visibility, connection.RemoteAddr()) {
			route.rejected.Add(1)
			g.emitAudit(route, "APPLICATION_GATEWAY_CONNECTION_REJECTED")
			_ = connection.Close()
			continue
		}
		route.connections.Add(1)
		g.emitAudit(route, "APPLICATION_GATEWAY_CONNECTION_ACCEPTED")
		go g.forwardConnection(route, connection)
	}
}

func (g *PocketGateway) forwardConnection(route *applicationGatewayRoute, downstream net.Conn) {
	defer downstream.Close()
	if len(route.upstreams) == 0 {
		return
	}
	start := int(route.next.Add(1)-1) % len(route.upstreams)
	var upstream net.Conn
	for offset := range route.upstreams {
		candidate := route.upstreams[(start+offset)%len(route.upstreams)]
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		connection, err := g.dial(ctx, "tcp", candidate)
		cancel()
		if err == nil {
			upstream = connection
			g.emitAudit(route, "APPLICATION_GATEWAY_CONNECTION_FORWARDED")
			break
		}
		route.dialFailures.Add(1)
	}
	if upstream == nil {
		g.emitAudit(route, "APPLICATION_GATEWAY_UPSTREAM_UNAVAILABLE")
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

func (g *PocketGateway) emitAudit(route *applicationGatewayRoute, kind string) {
	g.mu.RLock()
	sink := g.audit
	g.mu.RUnlock()
	if sink == nil {
		return
	}
	sink(PocketGatewayAuditEvent{
		Kind: kind, ApplicationID: route.applicationID, ServiceID: route.serviceID,
		Endpoint: route.endpoint, Visibility: route.visibility,
		OccurredAt: time.Now().UTC(),
	})
}

func applicationGatewaySourceAllowed(visibility string, address net.Addr) bool {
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

func closeApplicationGatewayRuntime(runtime *applicationGatewayRuntime) {
	if runtime == nil {
		return
	}
	for _, route := range runtime.routes {
		_ = route.listener.Close()
	}
}

func availableApplicationGatewayPort(allocated map[int]bool) (int, error) {
	for range 20 {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		port := listener.Addr().(*net.TCPAddr).Port
		_ = listener.Close()
		if !allocated[port] {
			return port, nil
		}
	}
	return 0, errors.New("could not allocate a unique TCP port")
}

func applicationGatewayTargetKey(serviceID, endpoint string) string {
	return serviceID + "\x00" + endpoint
}
