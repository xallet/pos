// Package peerroute defines the neutral contract for the local peer-route
// Organizer and its narrow host-only signing facade. The Package owns native
// networking; the kernel retains route authority, trust, and Node keys.
package peerroute

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	hostprotocol "github.com/xallet/xallet/protocol/host"
	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

const (
	Version       = "xallet.peer-route.v1"
	FacadeVersion = "xallet.peer-route-facade.v1"

	Capability       = "gateway.peer-route"
	ListenCapability = "gateway.peer-route.listen"

	OperationBind    = "bind"
	OperationStop    = "stop"
	OperationObserve = "observe"

	CredentialEnvironment     = "XALLET_PEER_ROUTE_CREDENTIAL"
	FacadeEndpointEnvironment = "XALLET_PEER_ROUTE_FACADE_ENDPOINT"
	FacadeSessionEnvironment  = "XALLET_PEER_ROUTE_FACADE_SESSION"

	MaxBodyBytes = 32 << 20
)

const (
	maxIdentifierBytes = 512
	maxMessageBytes    = 1024
)

var methodPattern = regexp.MustCompile(`^[!#$%&'*+.^_` + "`" + `|~0-9A-Za-z-]+$`)

// Request asks the selected Organizer to bind, stop, or observe one local
// listener. SecretDeliveries contains only an opaque one-time handle.
type Request struct {
	Protocol         string                     `json:"protocol"`
	RequestID        string                     `json:"requestId"`
	Operation        string                     `json:"operation"`
	LeaseID          string                     `json:"leaseId,omitempty"`
	PocketID         string                     `json:"pocketId,omitempty"`
	ItemID           string                     `json:"itemId,omitempty"`
	Hostname         string                     `json:"hostname,omitempty"`
	RouteProtocol    string                     `json:"routeProtocol,omitempty"`
	SecretDeliveries []secretdelivery.Reference `json:"secretDeliveries,omitempty"`
}

func NewRequest(requestID, operation, leaseID string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: strings.TrimSpace(operation), LeaseID: strings.TrimSpace(leaseID)}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported peer-route protocol %q", request.Protocol)
	}
	if !validIdentifier(request.RequestID) {
		return fmt.Errorf("peer-route request id is required and bounded")
	}
	switch request.Operation {
	case OperationBind:
		if !validIdentifier(request.LeaseID) || !validIdentifier(request.PocketID) || !validIdentifier(request.ItemID) {
			return fmt.Errorf("peer-route bind requires lease, Pocket, and Item identities")
		}
		if !validHostname(request.Hostname) {
			return fmt.Errorf("peer-route bind hostname is invalid")
		}
		if request.RouteProtocol != "http" && request.RouteProtocol != "ws" {
			return fmt.Errorf("peer-route bind protocol must be http or ws")
		}
		if len(request.SecretDeliveries) != 1 || request.SecretDeliveries[0].EnvironmentKey != CredentialEnvironment {
			return fmt.Errorf("peer-route bind requires one opaque route credential")
		}
		if err := secretdelivery.ValidateReferences(request.SecretDeliveries); err != nil {
			return err
		}
	case OperationStop:
		if request.LeaseID != "" && !validIdentifier(request.LeaseID) {
			return fmt.Errorf("peer-route stop lease id is invalid")
		}
		if hasRouteDefinition(request) || len(request.SecretDeliveries) != 0 {
			return fmt.Errorf("peer-route stop must not contain route configuration")
		}
	case OperationObserve:
		if !validIdentifier(request.LeaseID) {
			return fmt.Errorf("peer-route observation requires a lease id")
		}
		if hasRouteDefinition(request) || len(request.SecretDeliveries) != 0 {
			return fmt.Errorf("peer-route observation must not contain route configuration")
		}
	default:
		return fmt.Errorf("unsupported peer-route operation %q", request.Operation)
	}
	return nil
}

func hasRouteDefinition(request Request) bool {
	return request.PocketID != "" || request.ItemID != "" || request.Hostname != "" || request.RouteProtocol != ""
}

type Response struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
	OK        bool   `json:"ok"`
	Running   bool   `json:"running,omitempty"`
	LeaseID   string `json:"leaseId,omitempty"`
	Port      int    `json:"port,omitempty"`
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
}

func NewResponse(request Request) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, LeaseID: request.LeaseID}
}

func ErrorResponse(request Request, message string) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, LeaseID: request.LeaseID, Error: strings.TrimSpace(message)}
}

func (response Response) Validate(request Request) error {
	if response.Protocol != Version || response.RequestID != request.RequestID {
		return fmt.Errorf("peer-route response does not match its request")
	}
	if response.OK == (strings.TrimSpace(response.Error) != "") {
		return fmt.Errorf("peer-route response success and error state is invalid")
	}
	if len(response.Message) > maxMessageBytes || len(response.Error) > maxMessageBytes {
		return fmt.Errorf("peer-route response message is too large")
	}
	if response.LeaseID != "" && response.LeaseID != request.LeaseID {
		return fmt.Errorf("peer-route response lease does not match request")
	}
	if !response.OK {
		return nil
	}
	switch request.Operation {
	case OperationBind:
		if !response.Running || response.LeaseID != request.LeaseID || response.Port < 1 || response.Port > 65535 {
			return fmt.Errorf("peer-route bind response is incomplete")
		}
	case OperationStop:
		if response.Running || response.Port != 0 {
			return fmt.Errorf("peer-route stop response still reports a listener")
		}
	case OperationObserve:
		if response.Running && (response.Port < 1 || response.Port > 65535) {
			return fmt.Errorf("peer-route observation contains an invalid listener port")
		}
		if !response.Running && response.Port != 0 {
			return fmt.Errorf("stopped peer-route observation contains a listener port")
		}
	}
	return nil
}

// FacadeRequest carries only the request digest and route identity. Request
// bodies, credentials, headers, and Node private keys never cross this facade.
type FacadeRequest struct {
	Protocol   string    `json:"protocol"`
	RequestID  string    `json:"requestId"`
	PackageID  string    `json:"packageId"`
	Session    string    `json:"session"`
	LeaseID    string    `json:"leaseId"`
	Method     string    `json:"method"`
	RequestURI string    `json:"requestUri"`
	BodySHA256 string    `json:"bodySha256"`
	Deadline   time.Time `json:"deadline,omitempty"`
}

func NewFacadeRequest(requestID, packageID, session, leaseID, method, requestURI, bodySHA256 string) FacadeRequest {
	return FacadeRequest{
		Protocol: FacadeVersion, RequestID: strings.TrimSpace(requestID), PackageID: strings.TrimSpace(packageID),
		Session: strings.TrimSpace(session), LeaseID: strings.TrimSpace(leaseID), Method: strings.TrimSpace(method),
		RequestURI: strings.TrimSpace(requestURI), BodySHA256: strings.TrimSpace(bodySHA256),
	}
}

func (request FacadeRequest) Validate() error {
	if request.Protocol != FacadeVersion {
		return fmt.Errorf("unsupported peer-route facade protocol %q", request.Protocol)
	}
	if !validIdentifier(request.RequestID) || !validIdentifier(request.PackageID) || !validOpaque(request.Session) || !validIdentifier(request.LeaseID) {
		return fmt.Errorf("peer-route facade identity is required and bounded")
	}
	if !methodPattern.MatchString(request.Method) || strings.EqualFold(request.Method, http.MethodConnect) {
		return fmt.Errorf("peer-route facade method is invalid")
	}
	if err := validateRequestURI(request.RequestURI); err != nil {
		return err
	}
	digest, err := base64.RawStdEncoding.DecodeString(request.BodySHA256)
	if err != nil || len(digest) != 32 {
		return fmt.Errorf("peer-route facade requires a SHA-256 body digest")
	}
	return nil
}

type SigningHeaders struct {
	SourceNodeID string    `json:"sourceNodeId"`
	RouteLeaseID string    `json:"routeLeaseId"`
	Timestamp    time.Time `json:"timestamp"`
	Signature    string    `json:"signature"`
}

type FacadeResponse struct {
	Protocol     string                           `json:"protocol"`
	RequestID    string                           `json:"requestId"`
	OK           bool                             `json:"ok"`
	TargetURL    string                           `json:"targetUrl,omitempty"`
	Signing      SigningHeaders                   `json:"signing,omitempty"`
	HostDecision hostprotocol.EnforcementDecision `json:"hostDecision,omitempty"`
	Error        string                           `json:"error,omitempty"`
}

func NewFacadeResponse(request FacadeRequest, targetURL string, signing SigningHeaders, decision hostprotocol.EnforcementDecision) FacadeResponse {
	return FacadeResponse{
		Protocol: FacadeVersion, RequestID: request.RequestID, OK: true, TargetURL: targetURL,
		Signing: signing, HostDecision: decision,
	}
}

func ErrorFacadeResponse(request FacadeRequest, message string) FacadeResponse {
	return FacadeResponse{Protocol: FacadeVersion, RequestID: request.RequestID, Error: strings.TrimSpace(message)}
}

func (response FacadeResponse) Validate(request FacadeRequest) error {
	if response.Protocol != FacadeVersion || response.RequestID != request.RequestID {
		return fmt.Errorf("peer-route facade response does not match its request")
	}
	if response.OK == (strings.TrimSpace(response.Error) != "") {
		return fmt.Errorf("peer-route facade response success and error state is invalid")
	}
	if len(response.Error) > maxMessageBytes {
		return fmt.Errorf("peer-route facade response error is too large")
	}
	if !response.OK {
		return nil
	}
	parsed, err := url.Parse(response.TargetURL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return fmt.Errorf("peer-route facade response requires a credential-free HTTPS target")
	}
	if response.Signing.SourceNodeID == "" || response.Signing.RouteLeaseID != request.LeaseID || response.Signing.Timestamp.IsZero() || response.Signing.Signature == "" {
		return fmt.Errorf("peer-route facade response signing headers are incomplete")
	}
	if response.HostDecision.Capability != hostprotocol.CapabilityNetworkConnect || !response.HostDecision.Allowed || response.HostDecision.Permit == nil {
		return fmt.Errorf("peer-route facade response requires an allowed network-connect permit")
	}
	return nil
}

func DecodeBodyDigest(value string) ([32]byte, error) {
	var digest [32]byte
	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil || len(decoded) != len(digest) {
		return digest, fmt.Errorf("peer-route facade body digest is invalid")
	}
	copy(digest[:], decoded)
	return digest, nil
}

func EncodeBodyDigest(value [32]byte) string {
	return base64.RawStdEncoding.EncodeToString(value[:])
}

func validateRequestURI(value string) error {
	if value == "" || len(value) > 8192 || !strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("peer-route facade request URI is invalid")
	}
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.IsAbs() || parsed.Host != "" {
		return fmt.Errorf("peer-route facade request URI is invalid")
	}
	return nil
}

func validIdentifier(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= maxIdentifierBytes && !strings.ContainsAny(value, "\x00\r\n")
}

func validOpaque(value string) bool {
	return validIdentifier(value) && !strings.ContainsAny(value, " \t")
}

func validHostname(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 253 && !strings.ContainsAny(value, "\x00/\\?#@ :\t\r\n")
}
