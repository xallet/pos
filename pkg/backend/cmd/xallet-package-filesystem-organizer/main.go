package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	filesystemorganizer "github.com/xallet/xallet/components/organizers/filesystem-organizer"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

func main() {
	handler := filesystemorganizer.NewHandler(filesystemorganizer.Config{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-filesystem-organizer:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-filesystem-organizer:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-filesystem-organizer:", err)
		os.Exit(1)
	}
}
