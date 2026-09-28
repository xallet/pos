package runtime

import (
	"context"
	"errors"
	"fmt"

	transportipc "github.com/xallet/xallet/transport/ipc"
)

const peerRouteFacadeID = "peer-route-facade"

func (supervisor *Supervisor) StartPeerRouteFacade(ctx context.Context) error {
	if supervisor == nil || supervisor.peerRouteFacade == nil {
		return errors.New("peer-route facade requires a configured supervisor")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	supervisor.peerRouteFacadeMu.Lock()
	defer supervisor.peerRouteFacadeMu.Unlock()
	if supervisor.peerRouteFacadeServer != nil {
		return nil
	}
	endpoint, err := packageIPCEndpoint(supervisor.ipcRoot, peerRouteFacadeID)
	if err != nil {
		return err
	}
	if err := preparePackageEndpoint(ctx, endpoint); err != nil {
		return fmt.Errorf("prepare peer-route facade: %w", err)
	}
	server, err := transportipc.NewPeerRouteFacadeServer(endpoint, supervisor.peerRouteFacade.Forward)
	if err != nil {
		return fmt.Errorf("start peer-route facade: %w", err)
	}
	done := make(chan error, 1)
	supervisor.peerRouteFacadeServer = server
	supervisor.peerRouteFacadeDone = done
	go func() { done <- server.Serve(ctx) }()
	return nil
}

func (supervisor *Supervisor) StopPeerRouteFacade(ctx context.Context) error {
	if supervisor == nil {
		return nil
	}
	supervisor.peerRouteFacadeMu.Lock()
	server, done := supervisor.peerRouteFacadeServer, supervisor.peerRouteFacadeDone
	supervisor.peerRouteFacadeServer, supervisor.peerRouteFacadeDone = nil, nil
	supervisor.peerRouteFacadeMu.Unlock()
	if server == nil {
		if supervisor.peerRouteFacade != nil {
			supervisor.peerRouteFacade.Clear()
		}
		return nil
	}
	closeErr := server.Close()
	if supervisor.peerRouteFacade != nil {
		supervisor.peerRouteFacade.Clear()
	}
	if done == nil {
		return closeErr
	}
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case serveErr := <-done:
		if closeErr != nil {
			return closeErr
		}
		return serveErr
	case <-ctx.Done():
		return ctx.Err()
	}
}
