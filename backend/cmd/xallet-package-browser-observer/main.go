package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	browserobserver "github.com/akive/xallet/backend/components/managers/browser-observer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	handler := browserobserver.NewHandler(browserobserver.Config{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
			return handler.Handle(request)
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-browser-observer:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-browser-observer:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-browser-observer:", err)
		os.Exit(1)
	}
}
