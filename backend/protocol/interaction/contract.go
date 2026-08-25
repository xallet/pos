// Package interaction defines the provider-neutral contract for interaction
// engine Organizer Packages.
package interaction

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.interaction.v1"

const ProviderAPIVersion = "interaction.engine/v1alpha1"

const (
	OperationDiscover   = "discover"
	OperationConnect    = "connect"
	OperationInstance   = "instance"
	OperationDisconnect = "disconnect"
	OperationCall       = "call"
	OperationEvents     = "events"
	OperationSignal     = "signal"
)

type Request struct {
	Protocol         string          `json:"protocol"`
	RequestID        string          `json:"requestId"`
	Operation        string          `json:"operation"`
	ProviderURL      string          `json:"providerUrl"`
	TokenEnvironment string          `json:"tokenEnvironment,omitempty"`
	InstanceID       string          `json:"instanceId,omitempty"`
	Connect          *ConnectRequest `json:"connect,omitempty"`
	Call             *CallRequest    `json:"call,omitempty"`
	After            string          `json:"after,omitempty"`
	Limit            int             `json:"limit,omitempty"`
	Signal           *WebRTCSignal   `json:"signal,omitempty"`
}

type Response struct {
	Protocol   string          `json:"protocol"`
	RequestID  string          `json:"requestId"`
	OK         bool            `json:"ok"`
	Error      string          `json:"error,omitempty"`
	ErrorCode  string          `json:"errorCode,omitempty"`
	StatusCode int             `json:"statusCode,omitempty"`
	Engines    []Descriptor    `json:"engines,omitempty"`
	Instance   *Instance       `json:"instance,omitempty"`
	Call       *CallResponse   `json:"call,omitempty"`
	Events     *EventBatch     `json:"events,omitempty"`
	Messages   []WebRTCMessage `json:"messages,omitempty"`
}

type Descriptor struct {
	Adapter      string   `json:"adapter"`
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities"`
	Message      string   `json:"message,omitempty"`
}

type Spec struct {
	Adapter string          `json:"adapter"`
	Source  string          `json:"source,omitempty"`
	Options json.RawMessage `json:"options,omitempty"`
}

type TargetEndpoint struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	URL      string `json:"url"`
}

type Target struct {
	Kind      string            `json:"kind"`
	Endpoints []TargetEndpoint  `json:"endpoints,omitempty"`
	Handles   map[string]string `json:"handles,omitempty"`
}

func (t Target) Endpoint(protocol string) (TargetEndpoint, bool) {
	protocol = strings.TrimSpace(protocol)
	for _, endpoint := range t.Endpoints {
		if endpoint.Protocol == protocol && strings.TrimSpace(endpoint.URL) != "" {
			return endpoint, true
		}
	}
	return TargetEndpoint{}, false
}

type ConnectRequest struct {
	APIVersion string `json:"apiVersion"`
	InstanceID string `json:"instanceId"`
	Engine     Spec   `json:"engine"`
	Target     Target `json:"target"`
}

type Health struct {
	Status     string    `json:"status"`
	Message    string    `json:"message,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
}

type Instance struct {
	APIVersion   string   `json:"apiVersion"`
	InstanceID   string   `json:"instanceId"`
	Adapter      string   `json:"adapter"`
	Status       string   `json:"status"`
	Health       Health   `json:"health"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type CallRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type CallResponse struct {
	APIVersion string          `json:"apiVersion"`
	InstanceID string          `json:"instanceId"`
	Result     json.RawMessage `json:"result"`
}

type WebRTCSignal struct {
	Message WebRTCMessage `json:"message"`
}

type WebRTCMessage struct {
	Type      string          `json:"type"`
	SessionID string          `json:"sessionId"`
	From      string          `json:"from,omitempty"`
	To        string          `json:"to,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	SentAt    time.Time       `json:"sentAt"`
}

func (m WebRTCMessage) Validate() error {
	if strings.TrimSpace(m.Type) == "" {
		return fmt.Errorf("WebRTC message type is required")
	}
	if strings.TrimSpace(m.SessionID) == "" {
		return fmt.Errorf("WebRTC message session id is required")
	}
	return nil
}

type Event struct {
	Cursor     string    `json:"cursor,omitempty"`
	Type       string    `json:"type"`
	Status     string    `json:"status,omitempty"`
	Message    string    `json:"message,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

type EventBatch struct {
	APIVersion string  `json:"apiVersion"`
	InstanceID string  `json:"instanceId"`
	Events     []Event `json:"events"`
	Cursor     string  `json:"cursor"`
}

func NewRequest(requestID, operation, providerURL string) Request {
	return Request{
		Protocol: Version, RequestID: strings.TrimSpace(requestID),
		Operation: strings.TrimSpace(operation), ProviderURL: strings.TrimSpace(providerURL),
	}
}

func (r Request) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported interaction protocol %q", r.Protocol)
	}
	if strings.TrimSpace(r.RequestID) == "" {
		return fmt.Errorf("interaction request id is required")
	}
	if strings.TrimSpace(r.Operation) == "" {
		return fmt.Errorf("interaction operation is required")
	}
	if strings.TrimSpace(r.ProviderURL) == "" {
		return fmt.Errorf("interaction provider URL is required")
	}
	switch r.Operation {
	case OperationDiscover:
	case OperationConnect:
		if r.Connect == nil {
			return fmt.Errorf("interaction connect request is required")
		}
	case OperationInstance, OperationDisconnect, OperationEvents:
		if strings.TrimSpace(r.InstanceID) == "" {
			return fmt.Errorf("interaction instance id is required")
		}
	case OperationCall:
		if strings.TrimSpace(r.InstanceID) == "" {
			return fmt.Errorf("interaction instance id is required")
		}
		if r.Call == nil {
			return fmt.Errorf("interaction call request is required")
		}
	case OperationSignal:
		if strings.TrimSpace(r.InstanceID) == "" {
			return fmt.Errorf("interaction instance id is required")
		}
		if r.Signal == nil {
			return fmt.Errorf("interaction signal is required")
		}
	default:
		return fmt.Errorf("unsupported interaction operation %q", r.Operation)
	}
	if r.Operation == OperationCall && r.Call == nil {
		return fmt.Errorf("interaction call request is required")
	}
	if r.Operation == OperationEvents && r.Limit < 0 {
		return fmt.Errorf("interaction event limit cannot be negative")
	}
	return nil
}

func (r Response) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported interaction response protocol %q", r.Protocol)
	}
	if strings.TrimSpace(r.RequestID) == "" {
		return fmt.Errorf("interaction response request id is required")
	}
	if r.OK && strings.TrimSpace(r.Error) != "" {
		return fmt.Errorf("successful interaction response contains an error")
	}
	if !r.OK && strings.TrimSpace(r.Error) == "" {
		return fmt.Errorf("failed interaction response is missing an error")
	}
	return nil
}
