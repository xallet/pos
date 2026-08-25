// Package transport contains the replaceable client contracts shared by
// local, remote, and test Package transports.
package transport

import (
	"context"

	"github.com/akive/xallet/backend/protocol"
)

// PackageClient is the only client dependency a Package-facing caller needs.
// IPC, authenticated RPC, and in-memory test transports all implement it.
type PackageClient interface {
	Call(context.Context, protocol.Request) (protocol.Response, error)
}

// PackageCallFunc adapts a function into a PackageClient, which is useful for
// composition tests and small bridges that do not need connection state.
type PackageCallFunc func(context.Context, protocol.Request) (protocol.Response, error)

func (call PackageCallFunc) Call(ctx context.Context, request protocol.Request) (protocol.Response, error) {
	return call(ctx, request)
}
