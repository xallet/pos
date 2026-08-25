package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	virtualizerorganizer "github.com/akive/xallet/backend/components/organizers/virtualizer-organizer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	handler := virtualizerorganizer.NewHandler(virtualizerorganizer.Config{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer handler.Close(context.Background())
	endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT")
	if endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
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
