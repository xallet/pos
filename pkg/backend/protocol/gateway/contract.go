// Package gateway defines the typed Package boundary for application ingress.
// The kernel owns route authorization, durable route leases, and public route
// projection. A selected Organizer Package owns only the listeners, private
// upstream forwarding, and bounded route observations.
package gateway

import (
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.gateway.v1"

const (
	OperationPrepare  = "prepare"
	OperationActivate = "activate"
	OperationStop     = "stop"
	OperationObserve  = "observe"
)

const maxRoutes = 256
const maxEvents = 256

// Request carries one application gateway lifecycle operation. It deliberately
// excludes host paths, container-native IDs, credentials, request content, and
// external route hostnames. The kernel derives those separately from its
// authorized Pocket plan.
type Request struct {
	Protocol           string  `json:"protocol"`
	RequestID          string  `json:"requestId"`
	Operation          string  `json:"operation"`
	ApplicationID      string  `json:"applicationId,omitempty"`
	Routes             []Route `json:"routes,omitempty"`
	AfterEventSequence uint64  `json:"afterEventSequence,omitempty"`
}

// Route is the bounded private forwarding shape for one declared service
// endpoint. GatewayPort and BackendPorts may be zero during prepare; the
// Organizer returns their concrete values before the kernel starts workloads.
type Route struct {
	ServiceID     string `json:"serviceId"`
	Endpoint      string `json:"endpoint"`
	Protocol      string `json:"protocol"`
	Visibility    string `json:"visibility,omitempty"`
	RequestedPort int    `json:"requestedPort,omitempty"`
	GatewayPort   int    `json:"gatewayPort,omitempty"`
	BackendPorts  []int  `json:"backendPorts,omitempty"`
	Replicas      int    `json:"replicas"`
}

// RouteStatus is a privacy-safe projection of the Package's listener state.
// Backend ports are required only by the kernel for its next workload create
// invocation; they are not a public Computer graph projection.
type RouteStatus struct {
	ServiceID    string `json:"serviceId"`
	Endpoint     string `json:"endpoint"`
	GatewayPort  int    `json:"gatewayPort,omitempty"`
	BackendPorts []int  `json:"backendPorts,omitempty"`
	Connections  uint64 `json:"connections,omitempty"`
	DialFailures uint64 `json:"dialFailures,omitempty"`
	Rejected     uint64 `json:"rejected,omitempty"`
}

// Event is a bounded audit candidate emitted by the Organizer. Payload bytes,
// protocol content, source addresses, and private upstream targets never cross
// this boundary; the kernel still decides whether the kind becomes durable.
type Event struct {
	Sequence      uint64    `json:"sequence"`
	Kind          string    `json:"kind"`
	ApplicationID string    `json:"applicationId"`
	ServiceID     string    `json:"serviceId"`
	Endpoint      string    `json:"endpoint"`
	Visibility    string    `json:"visibility,omitempty"`
	OccurredAt    time.Time `json:"occurredAt"`
}

type Response struct {
	Protocol          string        `json:"protocol"`
	RequestID         string        `json:"requestId"`
	OK                bool          `json:"ok"`
	Running           bool          `json:"running,omitempty"`
	Message           string        `json:"message,omitempty"`
	Routes            []RouteStatus `json:"routes,omitempty"`
	Events            []Event       `json:"events,omitempty"`
	NextEventSequence uint64        `json:"nextEventSequence,omitempty"`
}

func NewRequest(requestID, operation, applicationID string) Request {
	return Request{Protocol: Version, RequestID: requestID, Operation: operation, ApplicationID: applicationID}
}

func (r Request) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported gateway protocol %q", r.Protocol)
	}
	if !validIdentifier(r.RequestID) {
		return fmt.Errorf("gateway request id is required")
	}
	switch r.Operation {
	case OperationPrepare, OperationActivate:
		if !validIdentifier(r.ApplicationID) {
			return fmt.Errorf("gateway application id is required")
		}
		if len(r.Routes) == 0 || len(r.Routes) > maxRoutes {
			return fmt.Errorf("gateway request requires between one and %d routes", maxRoutes)
		}
		seen := map[string]struct{}{}
		for _, route := range r.Routes {
			if err := route.Validate(r.Operation == OperationActivate); err != nil {
				return err
			}
			key := routeKey(route.ServiceID, route.Endpoint)
			if _, exists := seen[key]; exists {
				return fmt.Errorf("gateway request contains duplicate route %s", key)
			}
			seen[key] = struct{}{}
		}
	case OperationStop:
		if len(r.Routes) != 0 {
			return fmt.Errorf("gateway stop request must not include routes")
		}
	case OperationObserve:
		if !validIdentifier(r.ApplicationID) {
			return fmt.Errorf("gateway application id is required")
		}
		if len(r.Routes) != 0 {
			return fmt.Errorf("gateway observation request must not include routes")
		}
	default:
		return fmt.Errorf("unsupported gateway operation %q", r.Operation)
	}
	return nil
}

func (route Route) Validate(requireResolvedPorts bool) error {
	if !validIdentifier(route.ServiceID) || !validIdentifier(route.Endpoint) {
		return fmt.Errorf("gateway route requires service and endpoint identifiers")
	}
	switch route.Protocol {
	case "http", "ws", "tcp":
	default:
		return fmt.Errorf("gateway route %s has unsupported protocol", routeKey(route.ServiceID, route.Endpoint))
	}
	switch route.Visibility {
	case "", "private", "application", "host", "entity":
	default:
		return fmt.Errorf("gateway route %s has unsupported visibility", routeKey(route.ServiceID, route.Endpoint))
	}
	if route.Replicas < 1 || route.Replicas > 256 {
		return fmt.Errorf("gateway route %s has an invalid replica count", routeKey(route.ServiceID, route.Endpoint))
	}
	if !validPort(route.RequestedPort, true) || !validPort(route.GatewayPort, true) {
		return fmt.Errorf("gateway route %s has an invalid listener port", routeKey(route.ServiceID, route.Endpoint))
	}
	if len(route.BackendPorts) != 0 && len(route.BackendPorts) != route.Replicas {
		return fmt.Errorf("gateway route %s backend ports do not match replicas", routeKey(route.ServiceID, route.Endpoint))
	}
	for _, port := range route.BackendPorts {
		if !validPort(port, !requireResolvedPorts) {
			return fmt.Errorf("gateway route %s has an invalid backend port", routeKey(route.ServiceID, route.Endpoint))
		}
	}
	if requireResolvedPorts {
		if route.GatewayPort < 1 || len(route.BackendPorts) != route.Replicas {
			return fmt.Errorf("gateway route %s is not prepared", routeKey(route.ServiceID, route.Endpoint))
		}
	}
	return nil
}

func (r Response) Validate(request Request) error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported gateway response protocol %q", r.Protocol)
	}
	if r.RequestID != request.RequestID {
		return fmt.Errorf("gateway response request id does not match")
	}
	if len(r.Routes) > maxRoutes || len(r.Events) > maxEvents {
		return fmt.Errorf("gateway response exceeds protocol bounds")
	}
	seen := map[string]struct{}{}
	for _, route := range r.Routes {
		if !validIdentifier(route.ServiceID) || !validIdentifier(route.Endpoint) || !validPort(route.GatewayPort, false) {
			return fmt.Errorf("gateway response contains an invalid route")
		}
		key := routeKey(route.ServiceID, route.Endpoint)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("gateway response contains duplicate route %s", key)
		}
		seen[key] = struct{}{}
		for _, port := range route.BackendPorts {
			if !validPort(port, false) {
				return fmt.Errorf("gateway response contains an invalid backend port")
			}
		}
	}
	var previous uint64
	for _, event := range r.Events {
		if event.Sequence == 0 || event.Sequence <= previous || !validIdentifier(event.Kind) ||
			!validIdentifier(event.ApplicationID) || !validIdentifier(event.ServiceID) || !validIdentifier(event.Endpoint) || event.OccurredAt.IsZero() {
			return fmt.Errorf("gateway response contains an invalid event")
		}
		previous = event.Sequence
	}
	if r.NextEventSequence != 0 && r.NextEventSequence < previous {
		return fmt.Errorf("gateway response event cursor regressed")
	}
	return nil
}

func validPort(port int, allowZero bool) bool {
	return (allowZero && port == 0) || (port >= 1 && port <= 65535)
}

func validIdentifier(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, "\x00\r\n")
}

func routeKey(serviceID, endpoint string) string {
	return serviceID + "\x00" + endpoint
}
