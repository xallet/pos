package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	hostbroker "github.com/akive/xallet/backend/components/organizers/host-broker"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	handler := hostbroker.NewHandler(hostbroker.Config{
		PluginID: os.Getenv("XALLET_PACKAGE_ID"), Version: os.Getenv("XALLET_PACKAGE_VERSION"),
		RequireProcessIsolation: strings.EqualFold(strings.TrimSpace(os.Getenv("XALLET_HOST_ENFORCEMENT")), "strict"),
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-host-broker:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-host-broker:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-host-broker:", err)
		os.Exit(1)
	}
}
