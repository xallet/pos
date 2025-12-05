package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type Broadcaster struct {
	baseURL string
	client  *http.Client
}

func NewBroadcaster(baseURL string) *Broadcaster {
	return &Broadcaster{
		baseURL: baseURL,
		client: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (b *Broadcaster) Publish(ctx context.Context, session string, payload any) error {
	if b == nil || b.baseURL == "" {
		return nil
	}
	body, err := json.Marshal(map[string]any{
		"session": session,
		"payload": payload,
	})
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/publish", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build publish request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("publish request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("publish failed with status %d", resp.StatusCode)
	}
	return nil
}
