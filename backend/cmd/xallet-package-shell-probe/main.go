package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	shellprobeorganizer "github.com/akive/xallet/backend/components/organizers/shell-probe"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	config := shellprobeorganizer.Config{
		PluginID: os.Getenv("XALLET_PACKAGE_ID"),
		Version:  os.Getenv("XALLET_PACKAGE_VERSION"),
	}
	if payload := os.Getenv("XALLET_PACKAGE_CONFIG"); payload != "" {
		var declarative shellprobeorganizer.ManifestConfig
		if err := pluginprotocol.DecodeConfig([]byte(payload), &declarative); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-shell-probe: invalid Package config:", err)
			os.Exit(1)
		}
		if err := declarative.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-shell-probe: invalid Package config:", err)
			os.Exit(1)
		}
		config.MaxArgs = declarative.MaxArgs
	}
	handler := shellprobeorganizer.NewHandler(config)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-shell-probe:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-shell-probe:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-shell-probe:", err)
		os.Exit(1)
	}
}
