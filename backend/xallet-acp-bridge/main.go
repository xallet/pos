package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/akive/xallet/backend/xallet-acp-bridge/internal/acp"
	"github.com/akive/xallet/backend/xallet-acp-bridge/internal/sink"
)

func main() {
	logger := log.New(os.Stderr, "xallet-acp-bridge: ", log.LstdFlags|log.Lmsgprefix)

	config := sink.Config{
		EventSinkURL:       os.Getenv("XALLET_ACP_EVENT_SINK_URL"),
		EventSinkToken:     os.Getenv("XALLET_ACP_EVENT_SINK_TOKEN"),
		SourceNodeID:       os.Getenv("XALLET_ACP_SOURCE_NODE_ID"),
		DefaultWorkspaceID: os.Getenv("XALLET_ACP_DEFAULT_WORKSPACE_ID"),
		SessionPurpose:     envOrDefault("XALLET_ACP_SESSION_PURPOSE", "execution"),
		SessionTitle:       envOrDefault("XALLET_ACP_SESSION_TITLE", "ACP Session"),
	}

	client := sink.NewClient(config)
	server := acp.NewServer(logger, client)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := server.Serve(ctx, os.Stdin, os.Stdout); err != nil {
		logger.Printf("server stopped with error: %v", err)
		os.Exit(1)
	}
}

func envOrDefault(key string, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}

	return value
}
