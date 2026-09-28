package runtime

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// PeerRouteBinding is the local, short-lived realization of a replicated XNI
// lease. URL intentionally includes a per-binding Basic credential and is
// runtime-only: it is injected into the consumer Load, never replicated or
// persisted in Pocket intent.
type PeerRouteBinding struct {
	LeaseID  string
	Hostname string
	URL      string
}

// PeerRouteGateway is the kernel-side boundary for realizing local XNI route
// leases. Explicit compositions use an Organizer Package; the direct
// implementation remains only for unconfigured development and isolated
// tests.
type PeerRouteGateway interface {
	Bind(*ControlPlane, RouteLease) (PeerRouteBinding, error)
	Stop(string)
	Close()
	Prune(*ControlPlane)
}

// directPeerRouteGateway retains the former in-process listener for
// unconfigured development. It is never selected by an explicit composition.
type directPeerRouteGateway struct {
	mu     sync.Mutex
	routes map[string]*peerRouteGatewayRoute
	listen func(string, string) (net.Listener, error)
}

type peerRouteGatewayRoute struct {
	leaseID  string
	hostname string
	token    string
	listener net.Listener
	server   *http.Server
}

func NewPeerRouteGateway() PeerRouteGateway {
	return &directPeerRouteGateway{routes: map[string]*peerRouteGatewayRoute{}, listen: net.Listen}
}

// Bind realizes a lease only on its exact source Computer. The peer gateway
// still validates it again on every request, which makes a stale local
// listener harmless after lease expiry or release.
func (g *directPeerRouteGateway) Bind(control *ControlPlane, lease RouteLease) (PeerRouteBinding, error) {
	if control == nil {
		return PeerRouteBinding{}, ErrControlPlaneNotConfigured
	}
	identity, err := control.store.LocalIdentity()
	if err != nil {
		return PeerRouteBinding{}, err
	}
	if lease.ID == "" || lease.SourceNodeID != identity.NodeID || lease.TargetNodeID == identity.NodeID ||
		lease.Status != RouteLeaseActive || !lease.ExpiresAt.After(control.now()) || lease.Visibility != "entity" ||
		(lease.Protocol != "http" && lease.Protocol != "ws") || strings.TrimSpace(lease.Hostname) == "" {
		return PeerRouteBinding{}, errors.New("peer route lease is not locally bindable")
	}
	// Resolve the advertised target before exposing a container-visible local
	// URL. This validates entity membership, exact target trust, and the peer
	// gateway capability without issuing a real upstream request.
	if _, err := control.NewPeerGatewayRequest(lease.ID, http.MethodGet, "/", nil); err != nil {
		return PeerRouteBinding{}, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if route := g.routes[lease.ID]; route != nil {
		return peerRouteBinding(route), nil
	}
	token, err := peerRouteToken()
	if err != nil {
		return PeerRouteBinding{}, err
	}
	listener, err := g.listen("tcp", "0.0.0.0:0")
	if err != nil {
		return PeerRouteBinding{}, err
	}
	route := &peerRouteGatewayRoute{leaseID: lease.ID, hostname: lease.Hostname, token: token, listener: listener}
	route.server = &http.Server{Handler: peerRouteGatewayHandler{control: control, route: route}}
	g.routes[lease.ID] = route
	go func() { _ = route.server.Serve(listener) }()
	return peerRouteBinding(route), nil
}

func (g *directPeerRouteGateway) Stop(leaseID string) {
	g.mu.Lock()
	route := g.routes[leaseID]
	delete(g.routes, leaseID)
	g.mu.Unlock()
	if route != nil {
		_ = route.server.Close()
	}
}

func (g *directPeerRouteGateway) Close() {
	g.mu.Lock()
	routes := make([]*peerRouteGatewayRoute, 0, len(g.routes))
	for _, route := range g.routes {
		routes = append(routes, route)
	}
	g.routes = map[string]*peerRouteGatewayRoute{}
	g.mu.Unlock()
	for _, route := range routes {
		_ = route.server.Close()
	}
}

// Prune closes listeners whose durable route lease is no longer active on the
// local source Computer. It is safe to call on every reconciliation pass; the
// actual request path repeats the same lease check as defense in depth.
func (g *directPeerRouteGateway) Prune(control *ControlPlane) {
	if control == nil {
		return
	}
	identity, err := control.store.LocalIdentity()
	if err != nil {
		return
	}
	g.mu.Lock()
	leaseIDs := make([]string, 0, len(g.routes))
	for leaseID := range g.routes {
		leaseIDs = append(leaseIDs, leaseID)
	}
	g.mu.Unlock()
	for _, leaseID := range leaseIDs {
		lease, err := control.GetRouteLease(leaseID)
		if err != nil || lease.SourceNodeID != identity.NodeID || lease.Status != RouteLeaseActive || !lease.ExpiresAt.After(control.now()) {
			g.Stop(leaseID)
		}
	}
}

func peerRouteBinding(route *peerRouteGatewayRoute) PeerRouteBinding {
	port := route.listener.Addr().(*net.TCPAddr).Port
	address := &url.URL{Scheme: "http", User: url.UserPassword("xallet", route.token), Host: route.hostname + ":" + strconv.Itoa(port)}
	return PeerRouteBinding{LeaseID: route.leaseID, Hostname: route.hostname, URL: address.String()}
}

func peerRouteToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

type peerRouteGatewayHandler struct {
	control *ControlPlane
	route   *peerRouteGatewayRoute
}

func (h peerRouteGatewayHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		http.Error(w, "CONNECT is not supported by the peer route gateway", http.StatusMethodNotAllowed)
		return
	}
	username, token, ok := r.BasicAuth()
	if !ok || username != "xallet" || subtle.ConstantTimeCompare([]byte(token), []byte(h.route.token)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="Xallet route"`)
		http.Error(w, "Xallet peer route credential is required", http.StatusUnauthorized)
		return
	}
	proxy := &httputil.ReverseProxy{
		Director: func(outgoing *http.Request) {
			outgoing.URL.Scheme = "http"
			outgoing.URL.Host = "xallet-peer-route.invalid"
			outgoing.Host = ""
			outgoing.Header.Del("Authorization")
			outgoing.Header.Del("Proxy-Authorization")
			for _, key := range []string{"X-Xallet-Peer-Signature", "X-Xallet-Peer-Source", "X-Xallet-Peer-Timestamp", "X-Xallet-Peer-Route"} {
				outgoing.Header.Del(key)
			}
		},
		Transport: peerRouteTransport{control: h.control, leaseID: h.route.leaseID},
		ErrorHandler: func(response http.ResponseWriter, _ *http.Request, err error) {
			http.Error(response, "peer route unavailable: "+err.Error(), http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

type peerRouteTransport struct {
	control *ControlPlane
	leaseID string
}

var _ PeerRouteGateway = (*directPeerRouteGateway)(nil)

func (t peerRouteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	var body []byte
	if request.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(request.Body, peerGatewayMaxBody+1))
		if err != nil {
			return nil, err
		}
	}
	if len(body) > peerGatewayMaxBody {
		return nil, errors.New("peer route request body is too large")
	}
	outgoing, err := t.control.NewPeerGatewayRequest(t.leaseID, request.Method, request.URL.RequestURI(), body)
	if err != nil {
		return nil, err
	}
	outgoing = outgoing.WithContext(request.Context())
	signed := outgoing.Header.Clone()
	outgoing.Header = request.Header.Clone()
	outgoing.Header.Del("Authorization")
	outgoing.Header.Del("Proxy-Authorization")
	for _, key := range []string{"X-Xallet-Peer-Signature", "X-Xallet-Peer-Source", "X-Xallet-Peer-Timestamp", "X-Xallet-Peer-Route"} {
		outgoing.Header.Del(key)
	}
	for _, key := range []string{"X-Xallet-Peer-Signature", "X-Xallet-Peer-Source", "X-Xallet-Peer-Timestamp", "X-Xallet-Peer-Route"} {
		outgoing.Header[key] = signed.Values(key)
	}
	return t.control.client.Do(outgoing)
}
