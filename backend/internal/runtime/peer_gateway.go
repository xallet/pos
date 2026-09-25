package runtime

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

const (
	peerGatewayCapability = "xni.peer.gateway"
	peerGatewayMaxBody    = 32 << 20
)

// PeerGatewayRequest is the narrow, signed request contract between Main
// peers. It deliberately authorizes a single route lease, never an OCI engine
// or arbitrary host address.
type PeerGatewayRequest struct {
	SourceNodeID string
	RouteLeaseID string
	Timestamp    time.Time
	Signature    string
}

func peerGatewaySigningPayload(sourceNodeID, leaseID, method, requestURI string, timestamp time.Time, body []byte) string {
	digest := sha256.Sum256(body)
	return strings.Join([]string{
		"xallet-peer-gateway-v1", sourceNodeID, leaseID, method,
		requestURI, timestamp.UTC().Format(time.RFC3339Nano), base64.RawStdEncoding.EncodeToString(digest[:]),
	}, "\n")
}

// SignPeerGatewayRequest produces the headers used by a local XNI gateway
// driver when forwarding an entity-visible request to a trusted peer.
func (c *ControlPlane) SignPeerGatewayRequest(leaseID, method, requestURI string, body []byte) (PeerGatewayRequest, error) {
	identity, err := c.store.localIdentityForSigning()
	if err != nil {
		return PeerGatewayRequest{}, err
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return PeerGatewayRequest{}, errors.New("local peer has no valid signing key")
	}
	timestamp := c.now().UTC()
	payload := peerGatewaySigningPayload(identity.NodeID, leaseID, method, requestURI, timestamp, body)
	return PeerGatewayRequest{
		SourceNodeID: identity.NodeID,
		RouteLeaseID: leaseID,
		Timestamp:    timestamp,
		Signature:    base64.RawStdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(payload))),
	}, nil
}

// NewPeerGatewayRequest resolves a target Main peer's advertised XNI gateway
// and returns one route-scoped signed HTTP request. It is deliberately not a
// general peer HTTP client: the destination must own an active entity route
// lease and advertise xni.peer.gateway.
func (c *ControlPlane) NewPeerGatewayRequest(leaseID, method, path string, body []byte) (*http.Request, error) {
	if len(body) > peerGatewayMaxBody {
		return nil, errors.New("peer gateway request body is too large")
	}
	if strings.EqualFold(strings.TrimSpace(method), http.MethodConnect) {
		return nil, errors.New("CONNECT is not supported by the peer gateway")
	}
	lease, err := c.GetRouteLease(strings.TrimSpace(leaseID))
	if err != nil || lease.Status != RouteLeaseActive || !lease.ExpiresAt.After(c.now()) {
		return nil, errors.New("peer route is not active")
	}
	if lease.Visibility != "entity" || (lease.Protocol != "http" && lease.Protocol != "ws") {
		return nil, errors.New("peer route is not gateway eligible")
	}
	entity, err := c.GetEntity()
	if err != nil || lease.EntityID != entity.ID {
		return nil, errors.New("peer route is outside the active Entity")
	}
	target, found := c.store.GetNode(lease.TargetNodeID)
	if !found || target.EntityID != entity.ID || !isMainPeer(target) || (target.TrustLevel != NodeTrustPaired && target.TrustLevel != NodeTrustTrusted) {
		return nil, errors.New("peer route target is not a trusted Main peer")
	}
	endpoint, err := c.peerGatewayEndpoint(target.NodeID)
	if err != nil {
		return nil, err
	}
	// A peer gateway carries route request bodies, which can contain private
	// provider/account data. The node endpoint validator permits private HTTP
	// for device-local capabilities in general, but that is not sufficient for
	// a cross-Computer XNI route: its hop must always be encrypted.
	if parsed, parseErr := url.Parse(endpoint.URL); parseErr != nil || parsed.Scheme != "https" {
		return nil, errors.New("peer gateway endpoint requires https")
	}
	path = "/" + strings.TrimLeft(strings.TrimSpace(path), "/")
	relative, err := url.ParseRequestURI(path)
	if err != nil || relative.Host != "" || relative.Scheme != "" {
		return nil, errors.New("peer route path is invalid")
	}
	base, err := url.Parse(endpoint.URL)
	if err != nil {
		return nil, errors.New("peer gateway endpoint URL is invalid")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + url.PathEscape(lease.ID) + relative.Path
	base.RawPath = ""
	base.RawQuery = relative.RawQuery
	request, err := http.NewRequest(method, base.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	signed, err := c.SignPeerGatewayRequest(lease.ID, method, request.URL.RequestURI(), body)
	if err != nil {
		return nil, err
	}
	for key, values := range peerGatewayRequestHeaders(signed) {
		request.Header[key] = values
	}
	return request, nil
}

func (c *ControlPlane) peerGatewayEndpoint(nodeID string) (NodeEndpoint, error) {
	endpoints, err := c.ListEndpoints(nodeID)
	if err != nil {
		return NodeEndpoint{}, err
	}
	for _, endpoint := range endpoints {
		if endpoint.Capability == peerGatewayCapability && endpoint.Enabled {
			return endpoint, nil
		}
	}
	return NodeEndpoint{}, errors.New("peer route target has no enabled XNI gateway")
}

func (s *Server) handlePeerGateway(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		http.Error(w, "CONNECT is not supported by the peer gateway", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	leaseID, suffix, found := peerGatewayPath(r.URL.Path)
	if !found {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, peerGatewayMaxBody))
	if err != nil {
		http.Error(w, "peer gateway request body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	lease, err := control.GetRouteLease(leaseID)
	if err != nil || lease.Status != RouteLeaseActive || !lease.ExpiresAt.After(control.now()) {
		http.Error(w, "peer route is not active", http.StatusGone)
		return
	}
	if lease.Visibility != "entity" || (lease.Protocol != "http" && lease.Protocol != "ws") || lease.GatewayPort <= 0 {
		http.Error(w, "peer route is not gateway eligible", http.StatusForbidden)
		return
	}
	entity, err := control.GetEntity()
	if err != nil || lease.EntityID != entity.ID {
		http.Error(w, "peer route is outside the active Entity", http.StatusForbidden)
		return
	}
	identity, err := s.store.LocalIdentity()
	if err != nil || lease.TargetNodeID != identity.NodeID {
		http.Error(w, "peer route does not target this Computer", http.StatusForbidden)
		return
	}
	request, err := control.verifyPeerGatewayRequest(r, lease, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err := control.consumePeerGatewayRequest(request); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	// Keep the durable audit record intentionally metadata-only. Request paths,
	// queries, headers, and bodies can contain provider or account data and do
	// not belong in the Entity control plane.
	control.audit(lease.EntityID, "PEER_GATEWAY_REQUEST_ACCEPTED", lease.ID, map[string]any{
		"sourceNodeId": request.SourceNodeID,
		"targetNodeId": lease.TargetNodeID,
		"pocketId":     lease.PocketID,
		"routeKey":     lease.RouteKey,
		"method":       r.Method,
	})
	targetURL, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(lease.GatewayPort))
	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	proxy.Transport = s.ingressTransport
	direct := proxy.Director
	proxy.Director = func(outgoing *http.Request) {
		direct(outgoing)
		outgoing.URL.Path = suffix
		outgoing.URL.RawPath = ""
		outgoing.Header.Del("X-Xallet-Peer-Signature")
		outgoing.Header.Del("X-Xallet-Peer-Source")
		outgoing.Header.Del("X-Xallet-Peer-Timestamp")
		outgoing.Header.Del("X-Xallet-Peer-Route")
		outgoing.Header.Set("X-Xallet-Peer-Source", request.SourceNodeID)
		outgoing.Header.Set("X-Xallet-Peer-Route", lease.ID)
	}
	proxy.ErrorHandler = func(response http.ResponseWriter, _ *http.Request, proxyErr error) {
		http.Error(response, "peer route upstream unavailable", http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, r)
}

const (
	peerGatewayBasePath   = "/rpc/xallet.peer.v1/route-leases"
	peerGatewayPathPrefix = peerGatewayBasePath + "/"
)

func peerGatewayPath(requestPath string) (leaseID, suffix string, found bool) {
	const prefix = peerGatewayPathPrefix
	value := strings.TrimPrefix(requestPath, prefix)
	if value == requestPath || value == "" {
		return "", "", false
	}
	parts := strings.SplitN(value, "/", 2)
	if strings.TrimSpace(parts[0]) == "" {
		return "", "", false
	}
	suffix = "/"
	if len(parts) == 2 && parts[1] != "" {
		suffix += parts[1]
	}
	return parts[0], suffix, true
}

func (c *ControlPlane) verifyPeerGatewayRequest(r *http.Request, lease RouteLease, body []byte) (PeerGatewayRequest, error) {
	request := PeerGatewayRequest{
		SourceNodeID: strings.TrimSpace(r.Header.Get("X-Xallet-Peer-Source")),
		RouteLeaseID: strings.TrimSpace(r.Header.Get("X-Xallet-Peer-Route")),
		Signature:    strings.TrimSpace(r.Header.Get("X-Xallet-Peer-Signature")),
	}
	if request.SourceNodeID == "" || request.RouteLeaseID != lease.ID || request.Signature == "" {
		return request, errors.New("peer gateway signature is required")
	}
	if lease.SourceNodeID == "" || request.SourceNodeID != lease.SourceNodeID {
		return request, errors.New("peer gateway request does not match the route source")
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(r.Header.Get("X-Xallet-Peer-Timestamp")))
	if err != nil {
		return request, errors.New("peer gateway timestamp is invalid")
	}
	request.Timestamp = parsed.UTC()
	if request.Timestamp.Before(c.now().Add(-2*time.Minute)) || request.Timestamp.After(c.now().Add(time.Minute)) {
		return request, errors.New("peer gateway request has expired")
	}
	entity, err := c.GetEntity()
	if err != nil {
		return request, err
	}
	source, found := c.store.GetNode(request.SourceNodeID)
	if !found || source.EntityID != entity.ID || !isMainPeer(source) || (source.TrustLevel != NodeTrustPaired && source.TrustLevel != NodeTrustTrusted) {
		return request, errors.New("peer gateway source is not a trusted Main peer")
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return request, errors.New("peer gateway source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(request.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return request, errors.New("peer gateway signature is invalid")
	}
	payload := peerGatewaySigningPayload(request.SourceNodeID, lease.ID, r.Method, r.URL.RequestURI(), request.Timestamp, body)
	if !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(payload), signature) {
		return request, errors.New("peer gateway signature is invalid")
	}
	return request, nil
}

// consumePeerGatewayRequest durably rejects a replay of an already accepted
// route signature. The signature itself is public transport metadata, but the
// database retains only its hash and routing identity so it cannot become a
// source of provider request data.
func (c *ControlPlane) consumePeerGatewayRequest(request PeerGatewayRequest) error {
	now := c.now().UTC()
	if err := c.peerGatewayReceiptRepository().PrunePeerGatewayReceipts(now); err != nil {
		return fmt.Errorf("prune peer gateway receipts: %w", err)
	}
	digest := sha256.Sum256([]byte(request.Signature))
	signatureHash := base64.RawStdEncoding.EncodeToString(digest[:])
	// The receiver already verifies that timestamps are at most two minutes
	// old and one minute in the future. Retaining the receipt through that
	// whole interval makes an exact signed request single-use, including after
	// a daemon restart, without retaining it indefinitely.
	expiresAt := request.Timestamp.Add(2 * time.Minute)
	inserted, err := c.peerGatewayReceiptRepository().RecordPeerGatewayReceipt(packagekernel.PeerGatewayReceipt{
		SignatureHash: signatureHash,
		SourceNodeID:  request.SourceNodeID,
		RouteLeaseID:  request.RouteLeaseID,
		ExpiresAt:     expiresAt,
		AcceptedAt:    now,
	})
	if err != nil {
		return fmt.Errorf("record peer gateway receipt: %w", err)
	}
	if !inserted {
		return errors.New("peer gateway request was already accepted")
	}
	return nil
}

func (s *Server) peerGatewayEndpointURL() string {
	if s.controlAdvertiseURL == "" {
		return ""
	}
	return strings.TrimRight(s.controlAdvertiseURL, "/") + peerGatewayBasePath
}

func peerGatewayRequestHeaders(value PeerGatewayRequest) http.Header {
	headers := make(http.Header)
	headers.Set("X-Xallet-Peer-Source", value.SourceNodeID)
	headers.Set("X-Xallet-Peer-Route", value.RouteLeaseID)
	headers.Set("X-Xallet-Peer-Timestamp", value.Timestamp.UTC().Format(time.RFC3339Nano))
	headers.Set("X-Xallet-Peer-Signature", value.Signature)
	return headers
}
