package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"context"

	webvieworganizer "github.com/akive/xallet/backend/components/organizers/webview-organizer"
	xpostworker "github.com/akive/xallet/backend/components/workers/xpost"
	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

const composeURL = "https://x.com/compose/post"

func main() {
	var cdpAddr string
	var targetURL string
	var text string
	var publish bool
	var timeout time.Duration
	var screenshot string

	flag.StringVar(&cdpAddr, "cdp", envDefault("CDP_ADDR", "http://127.0.0.1:9222"), "Chromium CDP HTTP address")
	flag.StringVar(&targetURL, "url", envDefault("XPOST_URL", composeURL), "page URL to open before filling the composer")
	flag.StringVar(&text, "text", "", "post text; if empty, remaining args are joined")
	flag.BoolVar(&publish, "publish", false, "click the Post button after filling the composer")
	flag.DurationVar(&timeout, "timeout", 45*time.Second, "maximum time to wait for page controls")
	flag.StringVar(&screenshot, "screenshot", "", "optional path for a PNG screenshot after the flow")
	flag.Parse()

	if text == "" {
		text = strings.TrimSpace(strings.Join(flag.Args(), " "))
	}
	if text == "" {
		fatalf("missing post text; use --text or pass text as arguments")
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	options, err := json.Marshal(map[string]string{
		"address":     cdpAddr,
		"artifactDir": filepath.Dir(screenshot),
	})
	if err != nil {
		fatalf("encode webview options: %v", err)
	}
	controller, err := webvieworganizer.AttachController(ctx, webviewprotocol.Request{
		Protocol: webviewprotocol.Version, RequestID: "xpost:attach", Operation: webviewprotocol.OperationAttach,
		SessionID: "xpost", Adapter: "cdp", Address: cdpAddr, TargetURL: targetURL, Options: options,
	})
	if err != nil {
		fatalf("attach Webview Organizer: %v", err)
	}
	defer controller.Close(context.Background())

	result, err := xpostworker.Run(ctx, controller, xpostworker.Request{Text: text, Publish: publish})
	if err != nil {
		fatalf("run X post Worker: %v", err)
	}
	if result.Published {
		fmt.Println("post submitted")
	} else {
		fmt.Println("composer filled; pass --publish to click Post")
	}

	if screenshot != "" {
		artifacts, err := xpostworker.CaptureScreenshot(ctx, controller)
		if err != nil {
			fatalf("capture screenshot: %v", err)
		}
		if err := saveScreenshot(artifacts, screenshot); err != nil {
			fatalf("save screenshot: %v", err)
		}
		fmt.Printf("screenshot saved to %s\n", screenshot)
	}
}

func saveScreenshot(artifacts []webviewprotocol.Artifact, path string) error {
	if len(artifacts) == 0 {
		return errors.New("screenshot action returned no artifact")
	}
	artifactURL, err := url.Parse(artifacts[0].URI)
	if err != nil || artifactURL.Scheme != "file" {
		return errors.New("screenshot artifact did not contain a local file URI")
	}
	raw, err := os.ReadFile(filepath.FromSlash(artifactURL.Path))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return err
	}
	return os.Remove(filepath.FromSlash(artifactURL.Path))
}

func envDefault(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "xpost: "+format+"\n", args...)
	os.Exit(1)
}
