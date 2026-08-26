// xallet-package-acp packages ACP's long-lived stdio bridge and HTTP router as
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

	acpinterface "github.com/akive/xallet/backend/interfaces/acp"
	bridge "github.com/akive/xallet/backend/interfaces/acp/bridge"
	router "github.com/akive/xallet/backend/interfaces/acp/router"
	"github.com/akive/xallet/backend/interfaces/acp/sink"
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
		err = acpinterface.ServePlugin(os.Stdin, os.Stdout)
	case "bridge":
		err = runBridge()
	case "router":
		err = runRouter(os.Args[1:])
	default:
		err = fmt.Errorf("unknown ACP plugin mode %q (use plugin, bridge, or router)", mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "xallet-package-acp:", err)
		os.Exit(1)
	}
}
func runBridge() error {
	logger := log.New(os.Stderr, "xallet-package-acp bridge: ", log.LstdFlags|log.Lmsgprefix)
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
			log.Printf("xallet-package-acp router shutdown: %v", shutdownErr)
		}
	}()
	log.Printf("xallet-package-acp router listening on %s", config.Listen)
	return server.ListenAndServe()
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
