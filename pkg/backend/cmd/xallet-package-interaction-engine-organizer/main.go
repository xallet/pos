package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	interactionengineorganizer "github.com/xallet/xallet/components/organizers/interaction-engine-organizer"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

func main() {
	handler := interactionengineorganizer.NewHandler(interactionengineorganizer.Config{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
	if err := server.Serve(ctx); err != nil {
		os.Exit(1)
	}
}
