// Package httpdelivery is the scoped event-consumer Worker Package for
// outbound, kernel-signed HTTP event delivery.
package httpdelivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	deliveryprotocol "github.com/xallet/xallet/protocol/delivery"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/hostpermit"
	"github.com/xallet/xallet/sdk/networktarget"
)

const (
	DefaultPluginID      = "xallet.io/http-delivery"
	DefaultPluginVersion = "0.1.0"
	maxResponseDrain     = 64 << 10
)

type Config struct {
	PluginID string
	Version  string
	Client   *http.Client
}

type Handler struct {
	pluginID string
	version  string
	client   *http.Client
}

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.Client == nil {
		// A Host permit is for the declared endpoint, not an ambient HTTP
		// proxy. Do not let the Package turn a permitted target connection into
		// a connection to an unpermitted proxy process or host.
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		config.Client = &http.Client{Timeout: 10 * time.Second, Transport: transport}
	}
	// An outbound permit is bound to one destination. Redirecting would make a
	// second network connection without a permit for that destination.
	client := *config.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return Handler{pluginID: strings.TrimSpace(config.PluginID), version: strings.TrimSpace(config.Version), client: &client}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

func (h Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.pluginID) {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery Worker Package cannot handle this Package identity"))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindWorker {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery Package supports Worker operations only"))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "HTTP delivery Worker is ready"})
	case pluginprotocol.OperationEventConsume:
		return h.send(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, errors.New("unsupported HTTP delivery Worker operation"))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.pluginID, Version: h.version, Protocol: pluginprotocol.Version,
		Roles: []string{"worker"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceEventConsumer},
		Capabilities: []string{pluginprotocol.CapabilityEventConsume, pluginprotocol.CapabilityHealth},
		Provides:     []string{"event.delivery.http"},
		Permissions:  []string{"network:connect"},
		Requires: []pluginprotocol.Requirement{{
			PackageID: "xallet.io/host-broker", Capability: string(hostprotocol.CapabilityNetworkConnect), Role: "organizer",
		}},
	}
}

func (h Handler) send(parent context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	var input deliveryprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery request is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery request is invalid"))
	}
	if request.Authorization == nil || !request.Authorization.AllowsAction() || !request.Authorization.AllowsCapability(string(hostprotocol.CapabilityNetworkConnect)) {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery Worker is not authorized for network delivery"))
	}
	destination, err := networktarget.ConnectIntent(input.Endpoint)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery destination is invalid"))
	}
	if err := hostpermit.Validate(request, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &destination
	}, time.Now().UTC()); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery Host permit is invalid"))
	}

	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, input.Endpoint, bytes.NewReader(input.Envelope))
	if err != nil {
		return h.result(request, deliveryprotocol.NewResponse(input, false, 0, false, "delivery request could not be created"))
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("X-Xallet-Delivery-ID", input.DeliveryID)
	httpRequest.Header.Set("X-Xallet-Entity-ID", input.EntityID)
	httpRequest.Header.Set("X-Xallet-Source-Node", input.SourceNodeID)
	httpRequest.Header.Set("X-Xallet-Signature", input.Signature)
	httpRequest.Header.Set("Idempotency-Key", input.IdempotencyKey)

	response, err := h.client.Do(httpRequest)
	if err != nil {
		return h.result(request, deliveryprotocol.NewResponse(input, false, 0, true, "delivery target is unavailable"))
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxResponseDrain))
	if response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices {
		return h.result(request, deliveryprotocol.NewResponse(input, true, response.StatusCode, false, "delivery accepted"))
	}
	retryable := response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= http.StatusInternalServerError
	return h.result(request, deliveryprotocol.NewResponse(input, false, response.StatusCode, retryable, "delivery target returned HTTP "+strconv.Itoa(response.StatusCode)))
}

func (h Handler) result(request pluginprotocol.Request, response deliveryprotocol.Response) pluginprotocol.Response {
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("HTTP delivery response could not be encoded"))
	}
	status := "failed"
	if response.Accepted {
		status = "delivered"
	} else if response.Retryable {
		status = "retry"
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: status, Message: response.Message, Payload: payload})
}
