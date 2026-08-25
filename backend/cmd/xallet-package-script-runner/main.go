package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	scriptrunner "github.com/akive/xallet/backend/components/workers/script-runner"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func main() {
	handler := scriptrunner.NewHandler(scriptrunner.Config{})
	endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT")
	if endpoint != "" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		server, err := transportipc.NewPluginServer(endpoint, handler.HandleContext)
		if err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-script-runner:", err)
			os.Exit(1)
		}
		if err := server.Serve(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "xallet-package-script-runner:", err)
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-script-runner:", err)
		os.Exit(1)
	}
}
