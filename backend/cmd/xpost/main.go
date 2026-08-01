package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	mrand "math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	"context"

	"github.com/akive/xallet/backend/internal/display/cdp"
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

	ctxDeadline := time.Now().Add(timeout)
	target, err := cdp.CreatePage(context.Background(), cdpAddr, targetURL)
	if err != nil {
		fatalf("open compose page: %v", err)
	}

	client, err := cdp.Dial(target.WebSocketDebuggerURL)
	if err != nil {
		fatalf("connect to page websocket: %v", err)
	}
	defer client.Close()

	must(client.Call("Page.enable", nil, nil))
	must(client.Call("Runtime.enable", nil, nil))

	if err := waitReady(client, ctxDeadline); err != nil {
		fatalf("page did not become ready: %v", err)
	}

	if err := waitAndFillComposer(client, text, ctxDeadline); err != nil {
		fatalf("fill composer: %v", err)
	}

	if publish {
		if err := waitAndClickPost(client, ctxDeadline); err != nil {
			fatalf("click Post: %v", err)
		}
		fmt.Println("post submitted")
	} else {
		fmt.Println("composer filled; pass --publish to click Post")
	}

	if screenshot != "" {
		if err := saveScreenshot(client, screenshot); err != nil {
			fatalf("save screenshot: %v", err)
		}
		fmt.Printf("screenshot saved to %s\n", screenshot)
	}
}

func waitReady(c *cdp.Client, deadline time.Time) error {
	return poll(deadline, 500*time.Millisecond, func() (bool, error) {
		value, err := evalString(c, `document.readyState`)
		if err != nil {
			return false, nil
		}
		return value == "interactive" || value == "complete", nil
	})
}

func waitAndFillComposer(c *cdp.Client, text string, deadline time.Time) error {
	script := fmt.Sprintf(`(() => {
const text = %s;
const selectors = [
  'div[data-testid="tweetTextarea_0"]',
  'div[data-testid^="tweetTextarea_"]',
  'div[role="textbox"][contenteditable="true"]'
];
const el = selectors.map((s) => document.querySelector(s)).find(Boolean);
if (!el) return {ok:false, reason:'composer not found'};
el.scrollIntoView({block:'center'});
el.focus();
const paste = () => {
  try {
    const dt = new DataTransfer();
    dt.setData('text/plain', text);
    el.dispatchEvent(new ClipboardEvent('paste', {clipboardData: dt, bubbles: true, cancelable: true}));
    return true;
  } catch (_) {
    return false;
  }
};
paste();
if (!el.innerText || !el.innerText.includes(text)) {
  document.execCommand('selectAll', false, null);
  document.execCommand('insertText', false, text);
}
el.dispatchEvent(new InputEvent('input', {bubbles:true, inputType:'insertText', data:text}));
return {ok: (el.innerText || el.textContent || '').includes(text), reason: 'filled'};
})()`, jsString(text))

	return poll(deadline, 750*time.Millisecond, func() (bool, error) {
		var out struct {
			Result runtimeRemoteObject `json:"result"`
		}
		if err := c.Call("Runtime.evaluate", map[string]any{
			"expression":                  script,
			"awaitPromise":                true,
			"returnByValue":               true,
			"userGesture":                 true,
			"allowUnsafeEvalBlockedByCSP": true,
		}, &out); err != nil {
			return false, nil
		}
		res, _ := out.Result.Value.(map[string]any)
		return res["ok"] == true, nil
	})
}

func waitAndClickPost(c *cdp.Client, deadline time.Time) error {
	script := `(() => {
const selectors = [
  '[data-testid="tweetButton"]',
  '[data-testid="tweetButtonInline"]',
  'button[data-testid="tweetButton"]',
  'button[data-testid="tweetButtonInline"]'
];
const btn = selectors.map((s) => document.querySelector(s)).find((el) => el && !el.disabled && el.getAttribute('aria-disabled') !== 'true');
if (!btn) return {ok:false, reason:'post button not ready'};
btn.scrollIntoView({block:'center'});
btn.click();
return {ok:true};
})()`

	return poll(deadline, 750*time.Millisecond, func() (bool, error) {
		var out struct {
			Result runtimeRemoteObject `json:"result"`
		}
		if err := c.Call("Runtime.evaluate", map[string]any{
			"expression":    script,
			"awaitPromise":  true,
			"returnByValue": true,
			"userGesture":   true,
		}, &out); err != nil {
			return false, nil
		}
		res, _ := out.Result.Value.(map[string]any)
		return res["ok"] == true, nil
	})
}

func saveScreenshot(c *cdp.Client, path string) error {
	var out struct {
		Data string `json:"data"`
	}
	if err := c.Call("Page.captureScreenshot", map[string]any{"format": "png", "fromSurface": true}, &out); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(out.Data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func evalString(c *cdp.Client, expression string) (string, error) {
	var out struct {
		Result runtimeRemoteObject `json:"result"`
	}
	if err := c.Call("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
	}, &out); err != nil {
		return "", err
	}
	if out.Result.Value == nil {
		return "", nil
	}
	return fmt.Sprint(out.Result.Value), nil
}

func poll(deadline time.Time, every time.Duration, fn func() (bool, error)) error {
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := fn()
		if err != nil {
			lastErr = err
		}
		if ok {
			return nil
		}
		time.Sleep(every + time.Duration(mrand.Intn(250))*time.Millisecond)
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("timed out")
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func envDefault(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

func must(err error) {
	if err != nil {
		fatalf("%v", err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "xpost: "+format+"\n", args...)
	os.Exit(1)
}

type runtimeRemoteObject struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}
