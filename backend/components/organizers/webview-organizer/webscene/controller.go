// Package webscene exposes a page-provided scene bridge through Xallet's
// display interaction contract.
package webscene

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/akive/xallet/backend/components/organizers/webview-organizer/bridge"
	protocol "github.com/akive/xallet/backend/components/organizers/webview-organizer/cdp"
	orchestrator "github.com/akive/xallet/backend/protocol/webview"
)

const defaultTimeout = 30 * time.Second

type Adapter struct{}

type options struct {
	TargetURL string `json:"targetUrl,omitempty"`
}

type observeOptions struct {
	EventsAfter string   `json:"eventsAfter,omitempty"`
	EventTypes  []string `json:"eventTypes,omitempty"`
	EventLimit  int      `json:"eventLimit,omitempty"`
}

type controller struct {
	client *protocol.Client
}

var _ orchestrator.Controller = (*controller)(nil)
var _ orchestrator.EventController = (*controller)(nil)

func Attach(
	ctx context.Context,
) (orchestrator.Controller, error) {
	return AttachWithOptions(ctx, "", nil)
}

func AttachWithOptions(
	ctx context.Context,
	address string,
	rawOptions json.RawMessage,
) (orchestrator.Controller, error) {
	config, err := decodeOptions(rawOptions)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(address) == "" {
		return nil, errors.New("web-scene controller requires a CDP endpoint")
	}
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	target, err := selectTarget(ctx, address, config.TargetURL)
	if err != nil {
		return nil, fmt.Errorf("select web-scene page target: %w", err)
	}
	client, err := protocol.Dial(target.WebSocketDebuggerURL)
	if err != nil {
		return nil, fmt.Errorf("connect to web-scene page target: %w", err)
	}
	running := &controller{client: client}
	if err := client.CallContext(ctx, "Runtime.enable", nil, nil); err != nil {
		client.Close()
		return nil, fmt.Errorf("enable CDP Runtime domain: %w", err)
	}
	if err := running.waitForBridge(ctx); err != nil {
		client.Close()
		return nil, err
	}
	if err := running.validateBridge(ctx); err != nil {
		client.Close()
		return nil, err
	}
	return running, nil
}

func decodeOptions(raw json.RawMessage) (options, error) {
	if len(raw) == 0 {
		return options{}, nil
	}
	var value options
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return options{}, fmt.Errorf("decode web-scene controller options: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return options{}, errors.New("decode web-scene controller options: multiple JSON values")
	}
	return value, nil
}

func selectTarget(
	ctx context.Context,
	address string,
	targetURL string,
) (protocol.Target, error) {
	if strings.TrimSpace(targetURL) != "" {
		return protocol.CreatePage(ctx, address, targetURL)
	}
	targets, err := protocol.PageTargets(ctx, address)
	if err != nil {
		return protocol.Target{}, err
	}
	if len(targets) == 0 {
		return protocol.Target{}, errors.New("no browser page target is available")
	}
	return targets[0], nil
}

func (c *controller) Close(context.Context) error {
	return c.client.Close()
}

func (c *controller) Capabilities(
	ctx context.Context,
) ([]orchestrator.Capability, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()
	raw, err := c.evaluate(
		ctx,
		`Promise.resolve(window.jangolova.capabilities())`,
		false,
	)
	if err != nil {
		return nil, err
	}
	var capabilities []orchestrator.Capability
	if err := json.Unmarshal(raw, &capabilities); err != nil {
		return nil, fmt.Errorf("decode web-scene capabilities: %w", err)
	}
	return capabilities, nil
}

func (c *controller) Observe(
	ctx context.Context,
	request orchestrator.ObserveRequest,
) (orchestrator.Observation, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	config, err := decodeObserveOptions(request.Input)
	if err != nil {
		return orchestrator.Observation{}, err
	}
	query := bridge.EventQuery{
		After: config.EventsAfter,
		Types: config.EventTypes,
		Limit: config.EventLimit,
	}
	queryRaw, _ := json.Marshal(query)
	includeEvents := config.EventsAfter != "" ||
		len(config.EventTypes) != 0 ||
		config.EventLimit != 0
	expression := fmt.Sprintf(`Promise.all([
  Promise.resolve(window.jangolova.describe()),
  %s
]).then(([state, eventBatch]) => ({state, eventBatch}))`,
		func() string {
			if includeEvents {
				return fmt.Sprintf(
					`Promise.resolve(window.jangolova.events(%s))`,
					queryRaw,
				)
			}
			return `Promise.resolve({events:[],cursor:""})`
		}(),
	)
	raw, err := c.evaluate(ctx, expression, false)
	if err != nil {
		return orchestrator.Observation{}, err
	}
	var response struct {
		State      json.RawMessage   `json:"state"`
		EventBatch bridge.EventBatch `json:"eventBatch"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return orchestrator.Observation{}, fmt.Errorf(
			"decode web-scene observation: %w",
			err,
		)
	}
	return orchestrator.Observation{
		ObservedAt:  time.Now().UTC(),
		State:       response.State,
		Events:      response.EventBatch.Events,
		EventCursor: response.EventBatch.Cursor,
	}, nil
}

func decodeObserveOptions(raw json.RawMessage) (observeOptions, error) {
	if len(raw) == 0 {
		return observeOptions{}, nil
	}
	var value observeOptions
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return observeOptions{}, fmt.Errorf("decode web-scene observation input: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return observeOptions{}, errors.New(
			"decode web-scene observation input: multiple JSON values",
		)
	}
	if value.EventLimit < 0 || value.EventLimit > 1000 {
		return observeOptions{}, errors.New(
			"web-scene observation eventLimit must be between 0 and 1000",
		)
	}
	return value, nil
}

func (c *controller) Events(
	ctx context.Context,
	request orchestrator.EventRequest,
) (orchestrator.EventBatch, error) {
	if request.Limit < 0 || request.Limit > 1000 {
		return orchestrator.EventBatch{}, errors.New(
			"web-scene event limit must be between 0 and 1000",
		)
	}
	if request.Wait < 0 {
		return orchestrator.EventBatch{}, errors.New(
			"web-scene event wait duration cannot be negative",
		)
	}
	query := bridge.EventQuery{
		After: request.After,
		Types: request.Types,
		Limit: request.Limit,
	}
	deadline := time.Now().Add(request.Wait)
	for {
		batch, err := c.queryEvents(ctx, query)
		if err != nil {
			return orchestrator.EventBatch{}, err
		}
		query.After = batch.Cursor
		if len(batch.Events) != 0 || request.Wait == 0 || !time.Now().Before(deadline) {
			return orchestrator.EventBatch{
				Events: batch.Events,
				Cursor: batch.Cursor,
			}, nil
		}

		remaining := time.Until(deadline)
		if remaining > 50*time.Millisecond {
			remaining = 50 * time.Millisecond
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return orchestrator.EventBatch{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *controller) queryEvents(
	ctx context.Context,
	query bridge.EventQuery,
) (bridge.EventBatch, error) {
	rawQuery, err := json.Marshal(query)
	if err != nil {
		return bridge.EventBatch{}, err
	}
	callCtx, cancel := withTimeout(ctx)
	defer cancel()
	raw, err := c.evaluate(
		callCtx,
		fmt.Sprintf(`Promise.resolve(window.jangolova.events(%s))`, rawQuery),
		false,
	)
	if err != nil {
		return bridge.EventBatch{}, err
	}
	var batch bridge.EventBatch
	if err := json.Unmarshal(raw, &batch); err != nil {
		return bridge.EventBatch{}, fmt.Errorf("decode web-scene events: %w", err)
	}
	return batch, nil
}

func (c *controller) Act(
	ctx context.Context,
	request orchestrator.ActionRequest,
) (orchestrator.ActionResult, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()
	input := request.Input
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if !json.Valid(input) {
		return orchestrator.ActionResult{}, errors.New("web-scene action input is invalid JSON")
	}
	expression := fmt.Sprintf(
		`Promise.resolve(window.jangolova.act(%s,%s))`,
		jsString(request.Name),
		input,
	)
	output, err := c.evaluate(ctx, expression, true)
	if err != nil {
		return orchestrator.ActionResult{}, err
	}
	observation, err := c.Observe(ctx, orchestrator.ObserveRequest{})
	if err != nil {
		return orchestrator.ActionResult{}, fmt.Errorf(
			"capture web-scene action result: %w",
			err,
		)
	}
	return orchestrator.ActionResult{
		Output:      output,
		Observation: &observation,
	}, nil
}

func (c *controller) waitForBridge(ctx context.Context) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		raw, err := c.evaluate(ctx, `Boolean(
  window.jangolova &&
  typeof window.jangolova.hello === "function" &&
  typeof window.jangolova.capabilities === "function" &&
  typeof window.jangolova.describe === "function" &&
  typeof window.jangolova.act === "function" &&
  typeof window.jangolova.events === "function"
)`, false)
		if err == nil && string(raw) == "true" {
			return nil
		}
		select {
		case <-ctx.Done():
			diagnosticCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			diagnostic, _ := c.evaluate(diagnosticCtx, `({
  url: location.href,
  title: document.title,
  readyState: document.readyState,
  errors: window.__jangolovaErrors || [],
  resources: performance.getEntriesByType("resource").map((entry) => entry.name)
})`, false)
			cancel()
			return fmt.Errorf(
				"wait for web-scene bridge: %w; page=%s",
				ctx.Err(),
				diagnostic,
			)
		case <-ticker.C:
		}
	}
}

func (c *controller) validateBridge(ctx context.Context) error {
	_, err := bridge.ValidateConformance(
		ctx,
		bridgeCaller{controller: c},
		bridge.ConformanceOptions{},
	)
	if err != nil {
		return fmt.Errorf("validate web-scene bridge conformance: %w", err)
	}
	return nil
}

type bridgeCaller struct {
	controller *controller
}

func (b bridgeCaller) Call(
	ctx context.Context,
	method string,
	params json.RawMessage,
) (json.RawMessage, error) {
	switch method {
	case bridge.MethodHello,
		bridge.MethodCapabilities,
		bridge.MethodDescribe:
		return b.controller.evaluate(
			ctx,
			fmt.Sprintf(`Promise.resolve(window.jangolova[%s]())`, jsString(method)),
			false,
		)
	case bridge.MethodEvents:
		if len(params) == 0 {
			params = json.RawMessage(`{}`)
		}
		return b.controller.evaluate(
			ctx,
			fmt.Sprintf(
				`Promise.resolve(window.jangolova[%s](%s))`,
				jsString(method),
				params,
			),
			false,
		)
	case bridge.MethodAct:
		var request struct {
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, fmt.Errorf("decode bridge action call: %w", err)
		}
		if len(request.Input) == 0 {
			request.Input = json.RawMessage(`{}`)
		}
		return b.controller.evaluate(
			ctx,
			fmt.Sprintf(
				`Promise.resolve(window.jangolova[%s](%s,%s))`,
				jsString(method),
				jsString(request.Name),
				request.Input,
			),
			true,
		)
	default:
		return nil, fmt.Errorf("unsupported bridge method %q", method)
	}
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
		return nil, fmt.Errorf("web-scene evaluation failed: %s", message)
	}
	if len(response.Result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return response.Result.Value, nil
}

func withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, defaultTimeout)
}

func jsString(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
