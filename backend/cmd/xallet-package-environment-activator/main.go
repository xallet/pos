package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	environmentactivator "github.com/akive/xallet/backend/components/managers/environment-activator"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	config := environmentactivator.Config{PluginID: os.Getenv("XALLET_PACKAGE_ID"), Version: os.Getenv("XALLET_PACKAGE_VERSION")}
	if payload := os.Getenv("XALLET_PACKAGE_CONFIG"); payload != "" {
		if err := pluginprotocol.DecodeConfig([]byte(payload), &config.Manifest); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-environment-activator: invalid Package config:", err)
			os.Exit(1)
		}
	}
	if err := config.Manifest.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-environment-activator: invalid Package config:", err)
		os.Exit(1)
	}
	handler := environmentactivator.NewHandler(config)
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
