package sink

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Config struct {
	EventSinkURL       string
	EventSinkToken     string
	SourceNodeID       string
	DefaultWorkspaceID string
	SessionPurpose     string
	SessionTitle       string
}

type Client struct {
	httpClient *http.Client
	config     Config
}

type ActivityPayload struct {
	Schema     string          `json:"schema"`
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	OccurredAt string          `json:"occurredAt"`
	Source     ActivitySource  `json:"source"`
	Session    SessionPayload  `json:"session"`
	Task       *TaskPayload    `json:"task,omitempty"`
	Message    *MessagePayload `json:"message,omitempty"`
	Raw        map[string]any  `json:"raw,omitempty"`
}

type ActivitySource struct {
	System    string `json:"system"`
	Bridge    string `json:"bridge"`
	NodeID    string `json:"nodeId,omitempty"`
	ClientID  string `json:"clientId,omitempty"`
	SubjectID string `json:"subjectId,omitempty"`
}

type SessionPayload struct {
	ID          string         `json:"id"`
	Title       string         `json:"title,omitempty"`
	Purpose     string         `json:"purpose,omitempty"`
	WorkspaceID string         `json:"workspaceId,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type TaskPayload struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

type MessagePayload struct {
	Role string `json:"role"`
	Text string `json:"text,omitempty"`
}

type ActivityResponse struct {
	TaskID     string         `json:"taskId,omitempty"`
	State      string         `json:"state,omitempty"`
	Text       string         `json:"text,omitempty"`
	Artifacts  []any          `json:"artifacts,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	StopReason string         `json:"stopReason,omitempty"`
}

func NewClient(config Config) *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		config:     config,
	}
}

func (c *Client) Configure(config Config) {
	c.config = config
}

func (c *Client) Config() Config {
	return c.config
}

func (c *Client) Emit(ctx context.Context, payload ActivityPayload) (*ActivityResponse, error) {
	config := c.Config()
	if strings.TrimSpace(config.EventSinkURL) == "" {
		return &ActivityResponse{
			State:      "accepted",
			StopReason: "end_turn",
			Metadata: map[string]any{
				"delivered": false,
				"reason":    "event_sink_not_configured",
			},
		}, nil
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal xallet payload: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, config.EventSinkURL, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("build sink request: %w", err)
	}

	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	if config.EventSinkToken != "" {
		request.Header.Set("Authorization", "Bearer "+config.EventSinkToken)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("post xallet payload: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("read sink response: %w", err)
	}

	if response.StatusCode >= 400 {
		return nil, fmt.Errorf("sink failed with status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	result := &ActivityResponse{
		State:      "accepted",
		StopReason: "end_turn",
		Metadata: map[string]any{
			"delivered":  true,
			"httpStatus": response.StatusCode,
		},
	}

	if len(responseBody) == 0 {
		return result, nil
	}

	if err := json.Unmarshal(responseBody, result); err != nil {
		return nil, fmt.Errorf("decode sink response: %w", err)
	}
	if result.State == "" {
		result.State = "accepted"
	}
	if result.StopReason == "" {
		result.StopReason = "end_turn"
	}

	return result, nil
}
