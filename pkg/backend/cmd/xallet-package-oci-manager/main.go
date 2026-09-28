package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	ocimanager "github.com/xallet/xallet/components/managers/oci-manager"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

func main() {
	handler := ocimanager.NewHandler(ocimanager.Config{
		PluginID: os.Getenv("XALLET_PACKAGE_ID"),
		Version:  os.Getenv("XALLET_PACKAGE_VERSION"),
	})
	endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT")
	if endpoint != "" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-oci-manager:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-oci-manager:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-oci-manager:", err)
		os.Exit(1)
	}
}
