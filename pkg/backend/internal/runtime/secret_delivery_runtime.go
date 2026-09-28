package runtime

import (
	"context"
	"errors"
	"fmt"

	transportipc "github.com/xallet/xallet/transport/ipc"
)

const secretDeliveryFacadeID = "secret-delivery"

// StartSecretDeliveryFacade starts the private one-time secret transport used
// only by selected local Package processes. It is never a public API listener.
func (s *Supervisor) StartSecretDeliveryFacade(ctx context.Context) error {
	if s == nil || s.secretDelivery == nil {
		return errors.New("secret delivery requires a configured supervisor")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.secretDeliveryMu.Lock()
	defer s.secretDeliveryMu.Unlock()
	if s.secretDeliveryServer != nil {
		return nil
	}
	endpoint, err := packageIPCEndpoint(s.ipcRoot, secretDeliveryFacadeID)
	if err != nil {
		return err
	}
	if err := preparePackageEndpoint(ctx, endpoint); err != nil {
		return fmt.Errorf("prepare secret delivery facade: %w", err)
	}
	server, err := transportipc.NewSecretDeliveryServer(endpoint, s.secretDelivery.Resolve)
	if err != nil {
		return fmt.Errorf("start secret delivery facade: %w", err)
	}
	done := make(chan error, 1)
	s.secretDeliveryServer = server
	s.secretDeliveryDone = done
	go func() { done <- server.Serve(ctx) }()
	return nil
}

func (s *Supervisor) StopSecretDeliveryFacade(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.secretDeliveryMu.Lock()
	server, done := s.secretDeliveryServer, s.secretDeliveryDone
	s.secretDeliveryServer, s.secretDeliveryDone = nil, nil
	s.secretDeliveryMu.Unlock()
	if server == nil {
		if s.secretDelivery != nil {
			s.secretDelivery.Clear()
		}
		return nil
	}
	closeErr := server.Close()
	if s.secretDelivery != nil {
		s.secretDelivery.Clear()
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
