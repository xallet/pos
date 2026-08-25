package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	displayobserver "github.com/akive/xallet/backend/components/organizers/display-observer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	handler := displayobserver.NewHandler(displayobserver.Config{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
			return handler.Handle(request)
		})
		if err != nil {
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		os.Exit(1)
	}
}
