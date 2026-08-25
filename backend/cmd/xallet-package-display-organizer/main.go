package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	displayorganizer "github.com/akive/xallet/backend/components/organizers/display-organizer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	handler := displayorganizer.NewHandler(displayorganizer.Config{})
	endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT")
	if endpoint == "" {
		if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
			os.Exit(1)
		}
		return
	}
	server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
	if err != nil {
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := server.Serve(ctx); err != nil {
		os.Exit(1)
	}
}
