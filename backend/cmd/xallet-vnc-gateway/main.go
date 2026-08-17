package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display/vncgateway"
)

func main() {
	bind := envDefault("XALLET_VNC_GATEWAY_BIND", "127.0.0.1:6080")
	upstream := envDefault("XALLET_DISPLAY_UPSTREAM", envDefault("XALLET_VNC_UPSTREAM", "127.0.0.1:5999"))
	token := strings.TrimSpace(os.Getenv("XALLET_VNC_GATEWAY_TOKEN"))
	if token == "" {
		log.Fatal("XALLET_VNC_GATEWAY_TOKEN is required")
	}
	server := &http.Server{
		Addr:              bind,
		Handler:           (vncgateway.Server{Token: token, Upstream: upstream}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("Xallet display gateway listening on %s", bind)
	log.Fatal(server.ListenAndServe())
}

func envDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
