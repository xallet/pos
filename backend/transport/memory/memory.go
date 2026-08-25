// Package memory provides a synchronous in-memory Package transport for
// contract tests and kernel composition tests. It has no production network
// or process behavior.
package memory

import (
	"context"
	"fmt"

	"github.com/akive/xallet/backend/protocol"
)

type Handler func(context.Context, protocol.Request) protocol.Response

type Client struct {
	handler Handler
}

func New(handler Handler) (*Client, error) {
	if handler == nil {
		return nil, fmt.Errorf("memory Package handler is required")
	}
	return &Client{handler: handler}, nil
}

func (c *Client) Call(ctx context.Context, request protocol.Request) (protocol.Response, error) {
	if c == nil || c.handler == nil {
		return protocol.Response{}, fmt.Errorf("memory Package client is not configured")
	}
	if err := protocol.ValidateRequest(request); err != nil {
		return protocol.Response{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-ctx.Done():
		return protocol.Response{}, ctx.Err()
	default:
	}
	response := c.handler(ctx, request)
	if response.Protocol == "" {
		response.Protocol = protocol.PackageProtocolVersion
	}
	if response.RequestID == "" {
		response.RequestID = request.RequestID
	}
	if err := protocol.ValidateResponse(request, response); err != nil {
		return response, err
	}
	return response, nil
}
