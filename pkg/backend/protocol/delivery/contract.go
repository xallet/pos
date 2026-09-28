// Package delivery defines the bounded outbound-delivery contract used by an
// event-consumer Worker Package. The kernel chooses the route, signs the
// envelope, owns retries, and persists state; the Package only performs the
// permitted HTTP request.
package delivery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const Version = "xallet.delivery.v1"

const OperationSend = "send"

const (
	maxEndpointLength = 4096
	maxIdentifierSize = 512
	maxEnvelopeSize   = 1 << 20
	maxSignatureSize  = 1024
	maxMessageSize    = 512
)

// Request contains a kernel-signed, privacy-filtered event envelope. It has
// no credentials: endpoint credentials are forbidden and package secrets
// remain in a declared secret manager reference rather than this payload.
type Request struct {
	Protocol       string          `json:"protocol"`
	RequestID      string          `json:"requestId"`
	Operation      string          `json:"operation"`
	Endpoint       string          `json:"endpoint"`
	DeliveryID     string          `json:"deliveryId"`
	EntityID       string          `json:"entityId"`
	SourceNodeID   string          `json:"sourceNodeId"`
	Signature      string          `json:"signature"`
	IdempotencyKey string          `json:"idempotencyKey"`
	Envelope       json.RawMessage `json:"envelope"`
}

func NewSendRequest(requestID, endpoint, deliveryID, entityID, sourceNodeID, signature, idempotencyKey string, envelope json.RawMessage) Request {
	return Request{
		Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: OperationSend,
		Endpoint: strings.TrimSpace(endpoint), DeliveryID: strings.TrimSpace(deliveryID),
		EntityID: strings.TrimSpace(entityID), SourceNodeID: strings.TrimSpace(sourceNodeID),
		Signature: strings.TrimSpace(signature), IdempotencyKey: strings.TrimSpace(idempotencyKey),
		Envelope: append(json.RawMessage(nil), envelope...),
	}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported delivery protocol %q", request.Protocol)
	}
	if request.Operation != OperationSend {
		return fmt.Errorf("unsupported delivery operation %q", request.Operation)
	}
	for label, value := range map[string]string{
		"request id": request.RequestID, "delivery id": request.DeliveryID, "entity id": request.EntityID,
		"source Node id": request.SourceNodeID, "idempotency key": request.IdempotencyKey,
	} {
		if err := validIdentifier(label, value); err != nil {
			return err
		}
	}
	if strings.TrimSpace(request.Signature) == "" || len(request.Signature) > maxSignatureSize || strings.ContainsAny(request.Signature, "\x00\r\n") {
		return fmt.Errorf("delivery signature is invalid")
	}
	if err := validateEndpoint(request.Endpoint); err != nil {
		return err
	}
	if len(request.Envelope) == 0 || len(request.Envelope) > maxEnvelopeSize || !json.Valid(request.Envelope) || !bytes.HasPrefix(bytes.TrimSpace(request.Envelope), []byte("{")) {
		return fmt.Errorf("delivery envelope is invalid")
	}
	return nil
}

func validIdentifier(label, value string) error {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxIdentifierSize || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("delivery %s is invalid", label)
	}
	return nil
}

func validateEndpoint(raw string) error {
	if len(raw) == 0 || len(raw) > maxEndpointLength {
		return fmt.Errorf("delivery endpoint is invalid")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.User != nil || parsed.Hostname() == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("delivery endpoint is invalid")
	}
	switch strings.ToLower(strings.TrimSpace(parsed.Scheme)) {
	case "http", "https":
	default:
		return fmt.Errorf("delivery endpoint must use http or https")
	}
	if port := parsed.Port(); port != "" {
		value, parseErr := strconv.Atoi(port)
		if parseErr != nil || value < 1 || value > 65535 {
			return fmt.Errorf("delivery endpoint has an invalid port")
		}
	}
	return nil
}

// Response reports only the HTTP status and a bounded safe outcome. Response
// bodies remain inside the event-consumer Package so provider-native errors
// cannot leak into Xallet's graph, audit, or public APIs.
type Response struct {
	Protocol   string `json:"protocol"`
	RequestID  string `json:"requestId"`
	Accepted   bool   `json:"accepted"`
	StatusCode int    `json:"statusCode,omitempty"`
	Retryable  bool   `json:"retryable,omitempty"`
	Message    string `json:"message,omitempty"`
}

func NewResponse(request Request, accepted bool, statusCode int, retryable bool, message string) Response {
	return Response{
		Protocol: Version, RequestID: request.RequestID, Accepted: accepted,
		StatusCode: statusCode, Retryable: retryable, Message: strings.TrimSpace(message),
	}
}

func (response Response) Validate(request Request) error {
	if response.Protocol != Version {
		return fmt.Errorf("unsupported delivery response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return fmt.Errorf("delivery response request id does not match")
	}
	if response.StatusCode < 0 || response.StatusCode > 599 || response.StatusCode > 0 && response.StatusCode < 100 {
		return fmt.Errorf("delivery response status code is invalid")
	}
	if len(response.Message) > maxMessageSize || strings.ContainsAny(response.Message, "\x00\r\n") {
		return fmt.Errorf("delivery response message is invalid")
	}
	if response.Accepted && (response.StatusCode < 200 || response.StatusCode >= 300 || response.Retryable) {
		return fmt.Errorf("accepted delivery response is invalid")
	}
	return nil
}
