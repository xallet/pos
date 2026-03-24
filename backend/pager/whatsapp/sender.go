package whatsapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type MessageSender interface {
	SendText(ctx context.Context, to, text string) error
}

type sender struct {
	baseURL string
	user    string
	pass    string
	client  *http.Client
}

func NewSender(baseURL, user, pass string) MessageSender {
	if baseURL == "" {
		return nil
	}
	return &sender{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		user:    user,
		pass:    pass,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (s *sender) SendText(ctx context.Context, to, text string) error {
	if s == nil {
		return fmt.Errorf("sender not configured")
	}
	if !strings.Contains(to, "@") {
		to = strings.TrimSpace(to) + "@s.whatsapp.net"
	}
	body, err := json.Marshal(map[string]any{
		"phone":   to,
		"message": text,
	})
	if err != nil {
		return fmt.Errorf("marshal send payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/send/message", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build send request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if s.user != "" || s.pass != "" {
		token := base64.StdEncoding.EncodeToString([]byte(s.user + ":" + s.pass))
		req.Header.Set("Authorization", "Basic "+token)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("send failed: status %d", resp.StatusCode)
	}
	return nil
}
