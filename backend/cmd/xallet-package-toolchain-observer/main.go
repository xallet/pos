package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	config := toolchainobserver.Config{
		PluginID: os.Getenv("XALLET_PACKAGE_ID"),
		Version:  os.Getenv("XALLET_PACKAGE_VERSION"),
	}
	if payload := os.Getenv("XALLET_PACKAGE_CONFIG"); payload != "" {
		var declarative toolchainobserver.ManifestConfig
		if err := pluginprotocol.DecodeConfig([]byte(payload), &declarative); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-toolchain-observer: invalid Package config:", err)
			os.Exit(1)
		}
		if err := declarative.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-toolchain-observer: invalid Package config:", err)
			os.Exit(1)
		}
		config.Candidates = declarative.Candidates
		config.Provides = declarative.Provides
	}
	handler := toolchainobserver.NewHandler(config)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-toolchain-observer:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-toolchain-observer:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-toolchain-observer:", err)
		os.Exit(1)
	}
}
