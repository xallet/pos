package main

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"syscall"

	peerroutegateway "github.com/xallet/xallet/components/organizers/peer-route-gateway"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	peerroutefacade "github.com/xallet/xallet/sdk/peerroutefacade"
	secretdelivery "github.com/xallet/xallet/sdk/secretdelivery"
	transportipc "github.com/xallet/xallet/transport/ipc"
)

func main() {
	packageID := strings.TrimSpace(os.Getenv("XALLET_PACKAGE_ID"))
	if packageID == "" {
		packageID = peerroutegateway.DefaultPackageID
	}
	version := strings.TrimSpace(os.Getenv("XALLET_PACKAGE_VERSION"))
	secrets, err := secretdelivery.FromEnvironment(packageID)
	if err != nil {
		os.Exit(1)
	}
	facade, err := peerroutefacade.FromEnvironment(packageID)
	if err != nil {
		os.Exit(1)
	}
	handler := peerroutegateway.NewHandler(peerroutegateway.Config{
		PackageID: packageID, Version: version, Secrets: secrets, Facade: facade,
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if endpoint := os.Getenv("XALLET_PACKAGE_IPC_ENDPOINT"); endpoint != "" {
		server, serverErr := transportipc.NewPluginServer(endpoint, handler.HandleContext)
		if serverErr != nil {
			os.Exit(1)
		}
		if serveErr := server.Serve(ctx); serveErr != nil {
			os.Exit(1)
		}
		return
	}
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		os.Exit(1)
	}
}
