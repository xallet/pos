// Package secretdelivery provides the public client used by a Package to
// resolve a host-issued, one-time secret handle. It exposes no kernel state,
// database access, or general secret listing capability.
package secretdelivery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	secretprotocol "github.com/xallet/xallet/protocol/secretdelivery"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

type Resolver interface {
	Resolve(context.Context, secretprotocol.Reference) (string, error)
}

type Client struct {
	Endpoint  string
	PackageID string
	Session   string
	sequence  atomic.Uint64
}

func FromEnvironment(packageID string) (*Client, error) {
	client := &Client{
		Endpoint:  strings.TrimSpace(os.Getenv(secretprotocol.EndpointEnvironment)),
		PackageID: strings.TrimSpace(packageID),
		Session:   strings.TrimSpace(os.Getenv(secretprotocol.SessionEnvironment)),
	}
	if client.Endpoint == "" || client.PackageID == "" || client.Session == "" {
		return nil, errors.New("secret delivery endpoint, Package identity, and session are required")
	}
	return client, nil
}

func (c *Client) Resolve(ctx context.Context, reference secretprotocol.Reference) (string, error) {
	if c == nil || strings.TrimSpace(c.Endpoint) == "" || strings.TrimSpace(c.PackageID) == "" || strings.TrimSpace(c.Session) == "" {
		return "", errors.New("secret delivery client is not configured")
	}
	if err := reference.Validate(); err != nil {
		return "", err
	}
	requestID := fmt.Sprintf("secret:%d", c.sequence.Add(1))
	request := secretprotocol.NewRequest(requestID, c.PackageID, c.Session, reference.Handle)
	response, err := transportipc.SecretDeliveryCall(ctx, c.Endpoint, request)
	if err != nil {
		return "", err
	}
	if !response.OK {
		return "", errors.New(response.Error)
	}
	return response.Value, nil
}

var _ Resolver = (*Client)(nil)
