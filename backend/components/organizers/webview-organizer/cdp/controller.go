// Package cdp implements an interactive browser display controller backed by
// the Chrome DevTools Protocol.
package cdp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	orchestrator "github.com/akive/xallet/backend/protocol/webview"
)

const defaultActionTimeout = 30 * time.Second

type Options struct {
	Address     string `json:"address,omitempty"`
	TargetURL   string `json:"targetUrl,omitempty"`
	ArtifactDir string `json:"artifactDir,omitempty"`
}

type controller struct {
	client      *Client
	artifactDir string
}

var _ orchestrator.Controller = (*controller)(nil)

func Attach(
	ctx context.Context,
	config Options,
) (orchestrator.Controller, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	address := strings.TrimSpace(config.Address)
	if address == "" {
		return nil, errors.New("CDP address is required")
	}
	if err := validateAddress(address); err != nil {
		return nil, err
	}

	target, err := selectTarget(ctx, address, config.TargetURL)
	if err != nil {
		return nil, fmt.Errorf("select CDP page target: %w", err)
	}
	client, err := Dial(target.WebSocketDebuggerURL)
	if err != nil {
		return nil, fmt.Errorf("connect to CDP page target: %w", err)
	}
	if err := client.CallContext(ctx, "Page.enable", nil, nil); err != nil {
		client.Close()
		return nil, fmt.Errorf("enable CDP Page domain: %w", err)
	}
	if err := client.CallContext(ctx, "Runtime.enable", nil, nil); err != nil {
		client.Close()
		return nil, fmt.Errorf("enable CDP Runtime domain: %w", err)
	}

	artifactDir := strings.TrimSpace(config.ArtifactDir)
	if artifactDir == "" {
		artifactDir = filepath.Join(os.TempDir(), "xallet-artifacts")
	}
	return &controller{client: client, artifactDir: artifactDir}, nil
}

func DecodeOptions(raw json.RawMessage) (Options, error) {
	if len(raw) == 0 {
		return Options{}, nil
	}
	var value Options
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return Options{}, fmt.Errorf("decode CDP controller options: %w", err)
	}
	return value, nil
}

func validateAddress(address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return fmt.Errorf("parse CDP address: %w", err)
	}
	if parsed.Scheme != "http" {
		return fmt.Errorf("CDP address scheme must be http, got %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return errors.New("CDP address must include a host")
	}
	return nil
}

func selectTarget(ctx context.Context, address, targetURL string) (Target, error) {
	if strings.TrimSpace(targetURL) != "" {
		return CreatePage(ctx, address, targetURL)
	}
	targets, err := PageTargets(ctx, address)
	if err != nil {
		return Target{}, err
	}
	if len(targets) != 0 {
		return targets[0], nil
	}
	return CreatePage(ctx, address, "about:blank")
}

func (c *controller) Close(context.Context) error {
	return c.client.Close()
}

func (c *controller) Capabilities(context.Context) ([]orchestrator.Capability, error) {
	return capabilities(), nil
}

func capabilities() []orchestrator.Capability {
	return []orchestrator.Capability{
		{
			Name:        "navigate",
			Description: "Navigate the controlled browser page to a URL.",
			InputSchema: schema(`{
				"type":"object",
				"properties":{"url":{"type":"string"}},
				"required":["url"],
				"additionalProperties":false
			}`),
			Effect: orchestrator.EffectExternal,
		},
		{
			Name:        "fill",
			Description: "Replace the value or text content of an element selected with CSS.",
			InputSchema: schema(`{
				"type":"object",
				"properties":{
					"selector":{"type":"string"},
					"text":{"type":"string"}
				},
				"required":["selector","text"],
				"additionalProperties":false
			}`),
			Effect: orchestrator.EffectWrite,
		},
		{
			Name:        "click",
			Description: "Click a visible, enabled element selected with CSS.",
			InputSchema: schema(`{
				"type":"object",
				"properties":{"selector":{"type":"string"}},
				"required":["selector"],
				"additionalProperties":false
			}`),
			Effect: orchestrator.EffectExternal,
		},
		{
			Name:        "press",
			Description: "Send a keyboard key to the currently focused element.",
			InputSchema: schema(`{
				"type":"object",
				"properties":{
					"key":{"type":"string"},
					"code":{"type":"string"},
					"text":{"type":"string"}
				},
				"required":["key"],
				"additionalProperties":false
			}`),
			Effect: orchestrator.EffectExternal,
		},
		{
			Name:        "pointer.click",
			Description: "Click viewport or element-relative coordinates with native browser input.",
			InputSchema: schema(`{
				"type":"object",
				"properties":{
					"selector":{"type":"string"},
					"x":{"type":"number"},
					"y":{"type":"number"},
					"normalized":{"type":"boolean"},
					"button":{"enum":["left","middle","right","back","forward"]}
				},
				"required":["x","y"],
				"additionalProperties":false
			}`),
			Effect: orchestrator.EffectExternal,
		},
		{
			Name:        "screenshot",
			Description: "Capture the current page as a PNG artifact.",
			InputSchema: schema(`{
				"type":"object",
				"properties":{"fullPage":{"type":"boolean"}},
				"additionalProperties":false
			}`),
			Effect: orchestrator.EffectRead,
		},
	}
}

func schema(value string) json.RawMessage {
	return json.RawMessage(strings.Join(strings.Fields(value), ""))
}

func (c *controller) Observe(
	ctx context.Context,
	_ orchestrator.ObserveRequest,
) (orchestrator.Observation, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	state, err := c.evaluate(ctx, observationScript, false)
	if err != nil {
		return orchestrator.Observation{}, err
	}
	return orchestrator.Observation{
		ObservedAt: time.Now().UTC(),
		State:      state,
	}, nil
}

func (c *controller) Act(
	ctx context.Context,
	request orchestrator.ActionRequest,
) (orchestrator.ActionResult, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	switch request.Name {
	case "navigate":
		return c.navigate(ctx, request.Input)
	case "fill":
		return c.fill(ctx, request.Input)
	case "click":
		return c.click(ctx, request.Input)
	case "press":
		return c.press(ctx, request.Input)
	case "pointer.click":
		return c.pointerClick(ctx, request.Input)
	case "screenshot":
		return c.screenshot(ctx, request.Input)
	default:
		return orchestrator.ActionResult{}, fmt.Errorf(
			"CDP controller does not advertise capability %q",
			request.Name,
		)
	}
}

func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, defaultActionTimeout)
}

func (c *controller) navigate(
	ctx context.Context,
	raw json.RawMessage,
) (orchestrator.ActionResult, error) {
	var input struct {
		URL string `json:"url"`
	}
	if err := decodeActionInput(raw, &input); err != nil {
		return orchestrator.ActionResult{}, err
	}
	if strings.TrimSpace(input.URL) == "" {
		return orchestrator.ActionResult{}, errors.New("navigate.url is required")
	}

	var output struct {
		FrameID   string `json:"frameId"`
		ErrorText string `json:"errorText"`
	}
	if err := c.client.CallContext(ctx, "Page.navigate", map[string]any{
		"url": input.URL,
	}, &output); err != nil {
		return orchestrator.ActionResult{}, err
	}
	if output.ErrorText != "" {
		return orchestrator.ActionResult{}, errors.New(output.ErrorText)
	}
	if err := c.waitReady(ctx); err != nil {
		return orchestrator.ActionResult{}, err
	}
	return c.resultWithObservation(ctx, map[string]any{
		"url":     input.URL,
		"frameId": output.FrameID,
	})
}

func (c *controller) fill(
	ctx context.Context,
	raw json.RawMessage,
) (orchestrator.ActionResult, error) {
	var input struct {
		Selector string `json:"selector"`
		Text     string `json:"text"`
	}
	if err := decodeActionInput(raw, &input); err != nil {
		return orchestrator.ActionResult{}, err
	}
	if strings.TrimSpace(input.Selector) == "" {
		return orchestrator.ActionResult{}, errors.New("fill.selector is required")
	}

	script := fmt.Sprintf(`(() => {
const selector = %s;
const text = %s;
const element = document.querySelector(selector);
if (!element) return {ok:false,error:"element not found"};
if (element.disabled || element.getAttribute("aria-disabled") === "true") {
  return {ok:false,error:"element is disabled"};
}
element.scrollIntoView({block:"center",inline:"nearest"});
element.focus();
if (element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement) {
  const setter = Object.getOwnPropertyDescriptor(
    element instanceof HTMLInputElement ? HTMLInputElement.prototype : HTMLTextAreaElement.prototype,
    "value"
  ).set;
  setter.call(element, text);
} else if (element.isContentEditable) {
  let pasted = false;
  try {
    const data = new DataTransfer();
    data.setData("text/plain", text);
    pasted = element.dispatchEvent(new ClipboardEvent("paste", {
      clipboardData: data, bubbles: true, cancelable: true
    }));
  } catch (_) {}
  if (!pasted || !(element.innerText || element.textContent || "").includes(text)) {
    element.textContent = text;
  }
} else {
  return {ok:false,error:"element is not editable"};
}
element.dispatchEvent(new InputEvent("input",{bubbles:true,inputType:"insertText",data:text}));
element.dispatchEvent(new Event("change",{bubbles:true}));
return {ok:true,selector};
})()`, jsString(input.Selector), jsString(input.Text))
	output, err := c.evaluate(ctx, script, true)
	if err != nil {
		return orchestrator.ActionResult{}, err
	}
	if err := requireOK(output); err != nil {
		return orchestrator.ActionResult{}, err
	}
	return c.resultWithRawObservation(ctx, output)
}

func (c *controller) click(
	ctx context.Context,
	raw json.RawMessage,
) (orchestrator.ActionResult, error) {
	var input struct {
		Selector string `json:"selector"`
	}
	if err := decodeActionInput(raw, &input); err != nil {
		return orchestrator.ActionResult{}, err
	}
	if strings.TrimSpace(input.Selector) == "" {
		return orchestrator.ActionResult{}, errors.New("click.selector is required")
	}

	script := fmt.Sprintf(`(() => {
const selector = %s;
const element = document.querySelector(selector);
if (!element) return {ok:false,error:"element not found"};
if (element.disabled || element.getAttribute("aria-disabled") === "true") {
  return {ok:false,error:"element is disabled"};
}
const rect = element.getBoundingClientRect();
if (rect.width === 0 || rect.height === 0) return {ok:false,error:"element is not visible"};
element.scrollIntoView({block:"center",inline:"nearest"});
element.click();
return {ok:true,selector};
})()`, jsString(input.Selector))
	output, err := c.evaluate(ctx, script, true)
	if err != nil {
		return orchestrator.ActionResult{}, err
	}
	if err := requireOK(output); err != nil {
		return orchestrator.ActionResult{}, err
	}
	return c.resultWithRawObservation(ctx, output)
}

func (c *controller) press(
	ctx context.Context,
	raw json.RawMessage,
) (orchestrator.ActionResult, error) {
	var input struct {
		Key  string `json:"key"`
		Code string `json:"code"`
		Text string `json:"text"`
	}
	if err := decodeActionInput(raw, &input); err != nil {
		return orchestrator.ActionResult{}, err
	}
	if strings.TrimSpace(input.Key) == "" {
		return orchestrator.ActionResult{}, errors.New("press.key is required")
	}
	parameters := map[string]any{"key": input.Key}
	if input.Code != "" {
		parameters["code"] = input.Code
	}
	if input.Text != "" {
		parameters["text"] = input.Text
	}
	parameters["type"] = "keyDown"
	if err := c.client.CallContext(ctx, "Input.dispatchKeyEvent", parameters, nil); err != nil {
		return orchestrator.ActionResult{}, err
	}
	parameters["type"] = "keyUp"
	delete(parameters, "text")
	if err := c.client.CallContext(ctx, "Input.dispatchKeyEvent", parameters, nil); err != nil {
		return orchestrator.ActionResult{}, err
	}
	return c.resultWithObservation(ctx, map[string]any{
		"ok":  true,
		"key": input.Key,
	})
}

func (c *controller) pointerClick(
	ctx context.Context,
	raw json.RawMessage,
) (orchestrator.ActionResult, error) {
	var input struct {
		Selector   string   `json:"selector"`
		X          *float64 `json:"x"`
		Y          *float64 `json:"y"`
		Normalized bool     `json:"normalized"`
		Button     string   `json:"button"`
	}
	if err := decodeActionInput(raw, &input); err != nil {
		return orchestrator.ActionResult{}, err
	}
	if input.X == nil || input.Y == nil {
		return orchestrator.ActionResult{}, errors.New("pointer.click x and y are required")
	}
	if input.Normalized &&
		(*input.X < 0 || *input.X > 1 || *input.Y < 0 || *input.Y > 1) {
		return orchestrator.ActionResult{}, errors.New(
			"normalized pointer.click coordinates must be between 0 and 1",
		)
	}
	button := strings.TrimSpace(input.Button)
	if button == "" {
		button = "left"
	}
	switch button {
	case "left", "middle", "right", "back", "forward":
	default:
		return orchestrator.ActionResult{}, fmt.Errorf(
			"pointer.click button %q is not supported",
			button,
		)
	}

	positionScript := fmt.Sprintf(`(() => {
const selector = %s;
const requestedX = %s;
const requestedY = %s;
const normalized = %t;
let left = 0;
let top = 0;
let width = innerWidth;
let height = innerHeight;
if (selector) {
  const element = document.querySelector(selector);
  if (!element) return {ok:false,error:"element not found"};
  element.scrollIntoView({block:"center",inline:"nearest"});
  const rect = element.getBoundingClientRect();
  if (rect.width === 0 || rect.height === 0) {
    return {ok:false,error:"element is not visible"};
  }
  left = rect.left;
  top = rect.top;
  width = rect.width;
  height = rect.height;
}
const x = left + (normalized ? requestedX * width : requestedX);
const y = top + (normalized ? requestedY * height : requestedY);
if (x < 0 || y < 0 || x > innerWidth || y > innerHeight) {
  return {ok:false,error:"coordinates are outside the viewport"};
}
return {ok:true,selector:selector || null,x,y};
})()`,
		jsString(strings.TrimSpace(input.Selector)),
		jsonNumber(*input.X),
		jsonNumber(*input.Y),
		input.Normalized,
	)
	position, err := c.evaluate(ctx, positionScript, false)
	if err != nil {
		return orchestrator.ActionResult{}, err
	}
	if err := requireOK(position); err != nil {
		return orchestrator.ActionResult{}, err
	}
	var target struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	if err := json.Unmarshal(position, &target); err != nil {
		return orchestrator.ActionResult{}, fmt.Errorf("decode pointer position: %w", err)
	}

	common := map[string]any{
		"x":           target.X,
		"y":           target.Y,
		"button":      button,
		"clickCount":  1,
		"pointerType": "mouse",
	}
	moved := map[string]any{
		"type": "mouseMoved",
		"x":    target.X,
		"y":    target.Y,
	}
	if err := c.client.CallContext(ctx, "Input.dispatchMouseEvent", moved, nil); err != nil {
		return orchestrator.ActionResult{}, err
	}
	pressed := cloneMap(common)
	pressed["type"] = "mousePressed"
	if err := c.client.CallContext(ctx, "Input.dispatchMouseEvent", pressed, nil); err != nil {
		return orchestrator.ActionResult{}, err
	}
	released := cloneMap(common)
	released["type"] = "mouseReleased"
	if err := c.client.CallContext(ctx, "Input.dispatchMouseEvent", released, nil); err != nil {
		return orchestrator.ActionResult{}, err
	}
	return c.resultWithObservation(ctx, map[string]any{
		"ok":       true,
		"selector": strings.TrimSpace(input.Selector),
		"x":        target.X,
		"y":        target.Y,
		"button":   button,
	})
}

func (c *controller) screenshot(
	ctx context.Context,
	raw json.RawMessage,
) (orchestrator.ActionResult, error) {
	var input struct {
		FullPage bool `json:"fullPage"`
	}
	if err := decodeActionInput(raw, &input); err != nil {
		return orchestrator.ActionResult{}, err
	}
	parameters := map[string]any{
		"format":                "png",
		"fromSurface":           true,
		"captureBeyondViewport": input.FullPage,
	}
	var response struct {
		Data string `json:"data"`
	}
	if err := c.client.CallContext(ctx, "Page.captureScreenshot", parameters, &response); err != nil {
		return orchestrator.ActionResult{}, err
	}
	data, err := base64.StdEncoding.DecodeString(response.Data)
	if err != nil {
		return orchestrator.ActionResult{}, fmt.Errorf("decode screenshot: %w", err)
	}
	if err := os.MkdirAll(c.artifactDir, 0o750); err != nil {
		return orchestrator.ActionResult{}, fmt.Errorf("create artifact directory: %w", err)
	}
	file, err := os.CreateTemp(c.artifactDir, "browser-*.png")
	if err != nil {
		return orchestrator.ActionResult{}, fmt.Errorf("create screenshot artifact: %w", err)
	}
	path := file.Name()
	if _, err := file.Write(data); err != nil {
		file.Close()
		return orchestrator.ActionResult{}, fmt.Errorf("write screenshot artifact: %w", err)
	}
	if err := file.Close(); err != nil {
		return orchestrator.ActionResult{}, fmt.Errorf("close screenshot artifact: %w", err)
	}
	artifact := orchestrator.Artifact{
		Name:      filepath.Base(path),
		MediaType: "image/png",
		URI:       (&url.URL{Scheme: "file", Path: path}).String(),
	}
	output, _ := json.Marshal(map[string]any{"ok": true})
	return orchestrator.ActionResult{
		Output:    output,
		Artifacts: []orchestrator.Artifact{artifact},
	}, nil
}

func decodeActionInput(raw json.RawMessage, target any) error {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode action input: %w", err)
	}
	return nil
}

func (c *controller) waitReady(ctx context.Context) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, err := c.evaluate(ctx, `document.readyState`, false)
		if err == nil {
			var value string
			if json.Unmarshal(state, &value) == nil && (value == "interactive" || value == "complete") {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for page readiness: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func (c *controller) resultWithObservation(
	ctx context.Context,
	output any,
) (orchestrator.ActionResult, error) {
	raw, err := json.Marshal(output)
	if err != nil {
		return orchestrator.ActionResult{}, err
	}
	return c.resultWithRawObservation(ctx, raw)
}

func (c *controller) resultWithRawObservation(
	ctx context.Context,
	output json.RawMessage,
) (orchestrator.ActionResult, error) {
	observation, err := c.Observe(ctx, orchestrator.ObserveRequest{})
	if err != nil {
		return orchestrator.ActionResult{}, fmt.Errorf("capture resulting observation: %w", err)
	}
	return orchestrator.ActionResult{
		Output:      output,
		Observation: &observation,
	}, nil
}

func (c *controller) evaluate(
	ctx context.Context,
	expression string,
	userGesture bool,
) (json.RawMessage, error) {
	var response struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := c.client.CallContext(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"awaitPromise":  true,
		"returnByValue": true,
		"userGesture":   userGesture,
	}, &response); err != nil {
		return nil, err
	}
	if response.ExceptionDetails != nil {
		message := response.ExceptionDetails.Exception.Description
		if message == "" {
			message = response.ExceptionDetails.Text
		}
		return nil, fmt.Errorf("browser evaluation failed: %s", message)
	}
	if len(response.Result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return response.Result.Value, nil
}

func requireOK(raw json.RawMessage) error {
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("decode browser action result: %w", err)
	}
	if result.OK {
		return nil
	}
	if result.Error == "" {
		result.Error = "browser action failed"
	}
	return errors.New(result.Error)
}

func jsString(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func jsonNumber(value float64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func cloneMap(source map[string]any) map[string]any {
	target := make(map[string]any, len(source)+1)
	for key, value := range source {
		target[key] = value
	}
	return target
}

const observationScript = `(() => {
const visible = (element) => {
  const style = getComputedStyle(element);
  const rect = element.getBoundingClientRect();
  return style.visibility !== "hidden" && style.display !== "none" &&
    rect.width > 0 && rect.height > 0;
};
const selector = (element) => {
  if (element.id) return "#" + CSS.escape(element.id);
  const testID = element.getAttribute("data-testid");
  if (testID) return "[data-testid=" + JSON.stringify(testID) + "]";
  const name = element.getAttribute("name");
  if (name) return element.tagName.toLowerCase() + "[name=" + JSON.stringify(name) + "]";
  const parts = [];
  for (let node = element; node && node.nodeType === 1 && parts.length < 5; node = node.parentElement) {
    let part = node.tagName.toLowerCase();
    const siblings = node.parentElement
      ? [...node.parentElement.children].filter((item) => item.tagName === node.tagName)
      : [];
    if (siblings.length > 1) part += ":nth-of-type(" + (siblings.indexOf(node) + 1) + ")";
    parts.unshift(part);
  }
  return parts.join(" > ");
};
const elements = [...document.querySelectorAll(
  "a,button,input,textarea,select,[role],[contenteditable=true]"
)].filter(visible).slice(0, 200).map((element) => {
  const inputType = (element.getAttribute("type") || "").toLowerCase();
  const sensitive = inputType === "password";
  return {
    selector: selector(element),
    tag: element.tagName.toLowerCase(),
    role: element.getAttribute("role") || undefined,
    type: inputType || undefined,
    name: element.getAttribute("aria-label") ||
      element.getAttribute("placeholder") ||
      element.getAttribute("title") ||
      (element.innerText || "").trim().slice(0, 200) ||
      undefined,
    value: sensitive ? undefined : ("value" in element ? String(element.value) :
      (element.isContentEditable ? (element.textContent || "") : undefined)),
    disabled: Boolean(element.disabled) || element.getAttribute("aria-disabled") === "true"
  };
});
return {
  url: location.href,
  title: document.title,
  readyState: document.readyState,
  viewport: {width: innerWidth, height: innerHeight, devicePixelRatio},
  text: (document.body?.innerText || "").slice(0, 20000),
  elements
};
})()`
