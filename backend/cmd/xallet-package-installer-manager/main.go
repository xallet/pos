package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	installermanager "github.com/akive/xallet/backend/components/managers/installer-manager"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	config := installermanager.Config{
		PluginID: os.Getenv("XALLET_PACKAGE_ID"),
		Version:  os.Getenv("XALLET_PACKAGE_VERSION"),
	}
	if payload := os.Getenv("XALLET_PACKAGE_CONFIG"); payload != "" {
		var declarative installermanager.ManifestConfig
		if err := pluginprotocol.DecodeConfig([]byte(payload), &declarative); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-installer-manager: invalid Package config:", err)
			os.Exit(1)
		}
		if err := declarative.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-installer-manager: invalid Package config:", err)
			os.Exit(1)
		}
		config.Manager = declarative.Manager
		config.Recipes = declarative.Recipes
	}
	handler := installermanager.NewHandler(config)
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
