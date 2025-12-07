// Package intent contains helpers to classify inbound chat text into
// an intent for linking (username vs provider handle). It uses quick
// heuristics first and can fall back to an LLM if configured.
package intent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/akive/jangolova/backend/internal/ai"
)

type Result struct {
	Username  string
	UseHandle bool
}

// Classifier optionally refines intent via LLM when heuristics are inconclusive.
type Classifier struct {
	client *ai.OllamaClient
}

func NewClassifier(client *ai.OllamaClient) *Classifier {
	if client == nil {
		return nil
	}
	return &Classifier{client: client}
}

// ParseIntent tries to classify whether the message contains a username
// or indicates using the provider handle as the identifier. Basic heuristics first.
func ParseIntent(msg string) Result {
	msg = strings.TrimSpace(msg)
	lower := strings.ToLower(msg)

	// Heuristic: keywords indicating use of handle/phone/number.
	for _, kw := range []string{"use my number", "use this number", "use my phone", "use phone", "use this phone", "use my handle", "use this handle"} {
		if strings.Contains(lower, kw) {
			return Result{UseHandle: true}
		}
	}

	// Extract username after common cues.
	if u := extractUsername(msg); u != "" {
		return Result{Username: u}
	}

	return Result{}
}

var userRe = regexp.MustCompile(`(?i)(?:user(?:name)?|name|u)\s*[:\-]?\s*([A-Za-z0-9_.-]{3,})`)

func extractUsername(msg string) string {
	if m := userRe.FindStringSubmatch(msg); len(m) == 2 {
		return m[1]
	}
	// fallback: single token if message is a single word.
	fields := strings.Fields(msg)
	if len(fields) == 1 && len(fields[0]) >= 3 {
		return fields[0]
	}
	return ""
}

func (c *Classifier) Classify(ctx context.Context, msg string) (Result, error) {
	if c == nil || c.client == nil {
		return Result{}, fmt.Errorf("classifier not configured")
	}
	prompt := fmt.Sprintf(`Analyze the user's message to determine if they are specifying a username or want to use their current chat handle.

Message: "%s"

Respond with ONLY a JSON object with the following keys:
- "username": string (the username they provided, or an empty string if none).
- "use_handle": boolean (true if they want to use their current provider handle).
- "output": string (a brief explanation of your reasoning).

Do not include any other text, explanation, or markdown. Your entire response must be only the JSON object.`, msg)
	resp, err := c.client.Ask(ctx, prompt)
	if err != nil {
		return Result{}, err
	}

	// The model sometimes returns the JSON wrapped in markdown or with explanations.
	// Extract the core JSON object before unmarshalling.
	start := strings.Index(resp, "{")
	end := strings.LastIndex(resp, "}")
	if start != -1 && end != -1 && end > start {
		resp = resp[start : end+1]
	}

	var out struct {
		Username  string `json:"username"`
		UseHandle bool   `json:"use_handle"`
	}
	if err := json.Unmarshal([]byte(resp), &out); err != nil {
		return Result{}, fmt.Errorf("failed to unmarshal LLM response: %w, response was: %q", err, resp)
	}
	return Result{Username: strings.TrimSpace(out.Username), UseHandle: out.UseHandle}, nil
}
