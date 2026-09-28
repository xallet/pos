package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	applicationgateway "github.com/xallet/xallet/components/organizers/application-gateway"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

func main() {
	handler := applicationgateway.NewHandler(applicationgateway.Config{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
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
