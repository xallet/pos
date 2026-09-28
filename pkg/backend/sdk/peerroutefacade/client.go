// Package peerroutefacade provides the public Package-side client for the
// narrow host-only peer-route signing and Host-permit facade.
package peerroutefacade

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	peerroute "github.com/xallet/xallet/protocol/peerroute"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

type Planner interface {
	Forward(context.Context, string, string, string, [sha256.Size]byte) (peerroute.FacadeResponse, error)
}

type Client struct {
	Endpoint  string
	PackageID string
	Session   string
	sequence  atomic.Uint64
}

func FromEnvironment(packageID string) (*Client, error) {
	client := &Client{
		Endpoint:  strings.TrimSpace(os.Getenv(peerroute.FacadeEndpointEnvironment)),
		PackageID: strings.TrimSpace(packageID),
		Session:   strings.TrimSpace(os.Getenv(peerroute.FacadeSessionEnvironment)),
	}
	if client.Endpoint == "" || client.PackageID == "" || client.Session == "" {
		return nil, errors.New("peer-route facade endpoint, Package identity, and session are required")
	}
	return client, nil
}

func (client *Client) Forward(ctx context.Context, leaseID, method, requestURI string, bodyDigest [sha256.Size]byte) (peerroute.FacadeResponse, error) {
	if client == nil || strings.TrimSpace(client.Endpoint) == "" || strings.TrimSpace(client.PackageID) == "" || strings.TrimSpace(client.Session) == "" {
		return peerroute.FacadeResponse{}, errors.New("peer-route facade client is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	requestID := fmt.Sprintf("peer-route:%s:%d", strings.TrimSpace(leaseID), client.sequence.Add(1))
	request := peerroute.NewFacadeRequest(
		requestID, client.PackageID, client.Session, leaseID, method, requestURI, peerroute.EncodeBodyDigest(bodyDigest),
	)
	if deadline, ok := ctx.Deadline(); ok {
		request.Deadline = deadline.UTC()
	}
	response, err := transportipc.PeerRouteFacadeCall(ctx, client.Endpoint, request)
	if err != nil {
		return peerroute.FacadeResponse{}, err
	}
	if !response.OK {
		return response, errors.New(response.Error)
	}
	return response, nil
}

var _ Planner = (*Client)(nil)
