package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	softwareprobe "github.com/akive/xallet/backend/components/organizers/software-probe"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	config := softwareprobe.Config{
		PluginID: os.Getenv("XALLET_PACKAGE_ID"),
		Version:  os.Getenv("XALLET_PACKAGE_VERSION"),
	}
	if payload := os.Getenv("XALLET_PACKAGE_CONFIG"); payload != "" {
		var declarative softwareprobe.ManifestConfig
		if err := pluginprotocol.DecodeConfig([]byte(payload), &declarative); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-software-observer: invalid Package config:", err)
			os.Exit(1)
		}
		if err := declarative.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-software-observer: invalid Package config:", err)
			os.Exit(1)
		}
		config.Candidates = declarative.Candidates
	}
	handler := softwareprobe.NewHandler(config)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, err := transportipc.NewPluginServer(endpoint, func(_ context.Context, request pluginprotocol.Request) pluginprotocol.Response {
			return handler.Handle(request)
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-software-observer:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-software-observer:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-software-observer:", err)
		os.Exit(1)
	}
}
