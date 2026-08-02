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

type ApplicationGateway struct {
	mu           sync.RWMutex
	applications map[string]*applicationGatewayRuntime
	listen       func(string, string) (net.Listener, error)
	dial         func(context.Context, string, string) (net.Conn, error)
}

type applicationGatewayRuntime struct {
	routes map[string]*applicationGatewayRoute
}

type applicationGatewayRoute struct {
	listener     net.Listener
	upstreams    []string
	next         atomic.Uint64
	connections  atomic.Uint64
	dialFailures atomic.Uint64
}

type ApplicationGatewayRouteStats struct {
	Connections  uint64 `json:"connections"`
	DialFailures uint64 `json:"dialFailures"`
}

type ApplicationGatewayRouteView struct {
	PlannedRoute
	Stats ApplicationGatewayRouteStats `json:"stats"`
}

func NewApplicationGateway() *ApplicationGateway {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	return &ApplicationGateway{
		applications: map[string]*applicationGatewayRuntime{},
		listen:       net.Listen,
		dial:         dialer.DialContext,
	}
}

func (g *ApplicationGateway) Prepare(plan ApplicationPlan) (ApplicationPlan, error) {
	g.Stop(plan.ApplicationID)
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
	for _, service := range plan.Services {
		replicas[service.ServiceID] = service.Replicas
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
			return ApplicationPlan{}, fmt.Errorf("listen for Xallet route %s.%s: %w", target.service, target.endpoint, err)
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
				return ApplicationPlan{}, fmt.Errorf("allocate backend for Xallet route %s.%s: %w", target.service, target.endpoint, err)
			}
			backendPorts[index] = port
			allocated[port] = true
		}
		routeRuntime := &applicationGatewayRoute{listener: listener}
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
	g.applications[plan.ApplicationID] = runtime
	g.mu.Unlock()
	return plan, nil
}

func (g *ApplicationGateway) Endpoints(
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

func (g *ApplicationGateway) Stop(applicationID string) {
	g.mu.Lock()
	runtime := g.applications[applicationID]
	delete(g.applications, applicationID)
	g.mu.Unlock()
	closeApplicationGatewayRuntime(runtime)
}

func (g *ApplicationGateway) Has(applicationID string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.applications[applicationID] != nil
}

func (g *ApplicationGateway) Stats(applicationID, serviceID, endpoint string) ApplicationGatewayRouteStats {
	g.mu.RLock()
	runtime := g.applications[applicationID]
	g.mu.RUnlock()
	if runtime == nil {
		return ApplicationGatewayRouteStats{}
	}
	route := runtime.routes[applicationGatewayTargetKey(serviceID, endpoint)]
	if route == nil {
		return ApplicationGatewayRouteStats{}
	}
	return ApplicationGatewayRouteStats{
		Connections: route.connections.Load(), DialFailures: route.dialFailures.Load(),
	}
}

func (g *ApplicationGateway) serveRoute(route *applicationGatewayRoute) {
	for {
		connection, err := route.listener.Accept()
		if err != nil {
			return
		}
		route.connections.Add(1)
		go g.forwardConnection(route, connection)
	}
}

func (g *ApplicationGateway) forwardConnection(route *applicationGatewayRoute, downstream net.Conn) {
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
			break
		}
		route.dialFailures.Add(1)
	}
	if upstream == nil {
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
