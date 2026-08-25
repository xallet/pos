// Package xpost contains the Worker workflow for composing a post through an
// authorized Webview Organizer controller. Browser transport and page
// mechanics remain outside this Worker and are accessed only through the
// provider-neutral webview protocol.
package xpost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

const defaultTimeout = 45 * time.Second

var composerSelectors = []string{
	`div[data-testid="tweetTextarea_0"]`,
	`div[data-testid^="tweetTextarea_"]`,
	`div[role="textbox"][contenteditable="true"]`,
}

var postButtonSelectors = []string{
	`[data-testid="tweetButton"]`,
	`[data-testid="tweetButtonInline"]`,
	`button[data-testid="tweetButton"]`,
	`button[data-testid="tweetButtonInline"]`,
}

// Request describes one X post Worker run. The Worker does not own a browser
// address, session, credential, or provider-native client.
type Request struct {
	Text    string
	Publish bool
	Timeout time.Duration
}

// Result reports the provider-neutral outcome of the Worker flow.
type Result struct {
	Published   bool
	CompletedAt time.Time
}

// Run fills the X composer and optionally submits it through the supplied
// Webview Organizer controller.
func Run(ctx context.Context, controller webviewprotocol.Controller, request Request) (Result, error) {
	if controller == nil {
		return Result{}, errors.New("xpost Webview controller is required")
	}
	if strings.TrimSpace(request.Text) == "" {
		return Result{}, errors.New("xpost text is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if request.Timeout <= 0 {
		request.Timeout = defaultTimeout
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, request.Timeout)
		defer cancel()
	}

	if err := waitReady(ctx, controller); err != nil {
		return Result{}, fmt.Errorf("wait for page readiness: %w", err)
	}
	if err := waitAndFillComposer(ctx, controller, request.Text); err != nil {
		return Result{}, fmt.Errorf("fill composer: %w", err)
	}
	if request.Publish {
		if err := waitAndClickPost(ctx, controller); err != nil {
			return Result{}, fmt.Errorf("click Post: %w", err)
		}
	}

	return Result{Published: request.Publish, CompletedAt: time.Now().UTC()}, nil
}

// CaptureScreenshot asks the Webview Organizer for a screenshot artifact
// after Run. The artifact remains owned by the Organizer until the caller
// explicitly copies or serves it.
func CaptureScreenshot(ctx context.Context, controller webviewprotocol.Controller) ([]webviewprotocol.Artifact, error) {
	if controller == nil {
		return nil, errors.New("xpost Webview controller is required")
	}
	result, err := controller.Act(ctx, webviewprotocol.ActionRequest{Name: "screenshot"})
	if err != nil {
		return nil, err
	}
	if len(result.Artifacts) == 0 {
		return nil, errors.New("screenshot action returned no artifact")
	}
	return result.Artifacts, nil
}

func waitReady(ctx context.Context, controller webviewprotocol.Controller) error {
	return poll(ctx, 500*time.Millisecond, func() (bool, error) {
		_, err := controller.Observe(ctx, webviewprotocol.ObserveRequest{})
		return err == nil, nil
	})
}

func waitAndFillComposer(ctx context.Context, controller webviewprotocol.Controller, text string) error {
	return poll(ctx, 750*time.Millisecond, func() (bool, error) {
		for _, selector := range composerSelectors {
			input, err := json.Marshal(map[string]string{"selector": selector, "text": text})
			if err != nil {
				return false, err
			}
			if _, err := controller.Act(ctx, webviewprotocol.ActionRequest{Name: "fill", Input: input}); err == nil {
				return true, nil
			}
		}
		return false, nil
	})
}

func waitAndClickPost(ctx context.Context, controller webviewprotocol.Controller) error {
	return poll(ctx, 750*time.Millisecond, func() (bool, error) {
		for _, selector := range postButtonSelectors {
			input, err := json.Marshal(map[string]string{"selector": selector})
			if err != nil {
				return false, err
			}
			if _, err := controller.Act(ctx, webviewprotocol.ActionRequest{Name: "click", Input: input}); err == nil {
				return true, nil
			}
		}
		return false, nil
	})
}

func poll(ctx context.Context, every time.Duration, fn func() (bool, error)) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		ok, err := fn()
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		timer := time.NewTimer(every)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
