// xallet-plugin-acp packages ACP's long-lived stdio bridge and HTTP router as
// one replaceable Xallet interop plugin. The default mode speaks the versioned
// Xallet plugin protocol; helper modes own only ACP transport mechanics.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	bridge "github.com/akive/xallet/backend/cmd/xallet-plugin-acp/internal/bridge"
	router "github.com/akive/xallet/backend/cmd/xallet-plugin-acp/internal/router"
	"github.com/akive/xallet/backend/cmd/xallet-plugin-acp/internal/sink"
	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

const (
	pluginID      = "xallet.io/acp"
	pluginVersion = "0.1.0"
)

func main() {
	mode := "plugin"
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		mode = strings.ToLower(strings.TrimSpace(os.Args[1]))
		os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
	}

	var err error
	switch mode {
	case "plugin":
		err = pluginprotocol.Serve(os.Stdin, os.Stdout, handlePluginRequest)
	case "bridge":
		err = runBridge()
	case "router":
		err = runRouter(os.Args[1:])
	default:
		err = fmt.Errorf("unknown ACP plugin mode %q (use plugin, bridge, or router)", mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "xallet-plugin-acp:", err)
		os.Exit(1)
	}
}

func descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID:       pluginID,
		Version:  pluginVersion,
		Protocol: pluginprotocol.Version,
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{
			string(pluginprotocol.CapabilityValidate),
			string(pluginprotocol.CapabilityPlan),
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
			string(pluginprotocol.CapabilityHealth),
		},
	}
}

func handlePluginRequest(request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, descriptor())
	}
	if request.Plugin != pluginID {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported plugin %q", request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindManager {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("ACP plugin supports manager integrations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationValidate, pluginprotocol.OperationPlan, pluginprotocol.OperationApply, pluginprotocol.OperationObserve, pluginprotocol.OperationRemove, pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{
			Status:  "accepted",
			Message: "ACP interop plugin provides bridge and router transport helpers; Xallet core owns session, grants, approvals, and audit",
		})
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported ACP plugin operation %q", request.Operation))
	}
}

func runBridge() error {
	logger := log.New(os.Stderr, "xallet-plugin-acp bridge: ", log.LstdFlags|log.Lmsgprefix)
	client := sink.NewClient(sink.Config{
		EventSinkURL:       os.Getenv("XALLET_ACP_EVENT_SINK_URL"),
		EventSinkToken:     os.Getenv("XALLET_ACP_EVENT_SINK_TOKEN"),
		SourceNodeID:       os.Getenv("XALLET_ACP_SOURCE_NODE_ID"),
		DefaultWorkspaceID: os.Getenv("XALLET_ACP_DEFAULT_WORKSPACE_ID"),
		SessionPurpose:     envOrDefault("XALLET_ACP_SESSION_PURPOSE", "execution"),
		SessionTitle:       envOrDefault("XALLET_ACP_SESSION_TITLE", "ACP Session"),
	})
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return bridge.NewServer(logger, client).Serve(ctx, os.Stdin, os.Stdout)
}

func runRouter(args []string) error {
	configPath := envOrDefault("XALLET_ACP_ROUTER_CONFIG", "config.json")
	flags := flag.NewFlagSet("router", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.StringVar(&configPath, "config", configPath, "Path to the ACP router config file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	config, err := router.LoadConfig(configPath)
	if err != nil {
		return fmt.Errorf("load router config: %w", err)
	}
	server, err := router.NewServer(config)
	if err != nil {
		return fmt.Errorf("create router: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		if shutdownErr := server.Shutdown(); shutdownErr != nil && !errors.Is(shutdownErr, context.Canceled) {
			log.Printf("xallet-plugin-acp router shutdown: %v", shutdownErr)
		}
	}()
	log.Printf("xallet-plugin-acp router listening on %s", config.Listen)
	return server.ListenAndServe()
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
