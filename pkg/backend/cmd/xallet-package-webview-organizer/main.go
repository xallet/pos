package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	webvieworganizer "github.com/xallet/xallet/components/organizers/webview-organizer"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

func main() {
	handler := webvieworganizer.NewHandler(webvieworganizer.Config{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer handler.Close(context.Background())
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
