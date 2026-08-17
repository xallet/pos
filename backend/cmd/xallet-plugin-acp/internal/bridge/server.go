package acp

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akive/xallet/backend/cmd/xallet-plugin-acp/internal/sink"
)

const (
	jsonrpcVersion = "2.0"

	errorCodeParse          = -32700
	errorCodeInvalidRequest = -32600
	errorCodeMethodNotFound = -32601
	errorCodeInvalidParams  = -32602
	errorCodeInternal       = -32603
)

type Server struct {
	logger *log.Logger
	sink   *sink.Client

	writerMu sync.Mutex

	mu       sync.Mutex
	sessions map[string]*sessionRecord
	tasks    map[string]*taskRecord
}

type sessionRecord struct {
	ID          string
	Title       string
	Purpose     string
	WorkspaceID string
	Status      string
	Messages    []chatMessage
	Metadata    map[string]any
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type chatMessage struct {
	ID        string
	Role      string
	Text      string
	CreatedAt time.Time
	Metadata  map[string]any
}

type taskRecord struct {
	ID          string
	SessionID   string
	WorkspaceID string
	State       string
	Artifacts   []any
	Metadata    map[string]any
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func NewServer(logger *log.Logger, sinkClient *sink.Client) *Server {
	return &Server{
		logger:   logger,
		sink:     sinkClient,
		sessions: map[string]*sessionRecord{},
		tasks:    map[string]*taskRecord{},
	}
}

func (s *Server) Serve(ctx context.Context, input io.Reader, output io.Writer) error {
	reader := bufio.NewReader(input)
	var workers sync.WaitGroup

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		payload, err := readMessage(reader)
		if err != nil {
			if err == io.EOF {
				workers.Wait()
				return nil
			}

			s.logger.Printf("read error: %v", err)
			if writeErr := s.writeResponse(output, responseMessage{
				JSONRPC: jsonrpcVersion,
				Error: &responseError{
					Code:    errorCodeParse,
					Message: "Failed to read ACP message.",
					Data:    err.Error(),
				},
			}); writeErr != nil {
				return writeErr
			}

			continue
		}

		var request requestMessage
		if err := json.Unmarshal(payload, &request); err != nil {
			s.logger.Printf("decode error: %v", err)
			if writeErr := s.writeResponse(output, responseMessage{
				JSONRPC: jsonrpcVersion,
				Error: &responseError{
					Code:    errorCodeParse,
					Message: "Failed to decode JSON-RPC payload.",
					Data:    err.Error(),
				},
			}); writeErr != nil {
				return writeErr
			}

			continue
		}

		requestCopy := request
		workers.Add(1)
		go func() {
			defer workers.Done()

			response := s.handle(ctx, requestCopy, output)
			if requestCopy.ID == nil {
				return
			}

			if err := s.writeResponse(output, response); err != nil {
				s.logger.Printf("write response error: %v", err)
			}
		}()
	}
}

func (s *Server) handle(ctx context.Context, request requestMessage, output io.Writer) responseMessage {
	if request.JSONRPC != "" && request.JSONRPC != jsonrpcVersion {
		return s.errorResponse(request.ID, errorCodeInvalidRequest, "Unsupported JSON-RPC version.", request.JSONRPC)
	}

	params := map[string]any{}
	if len(request.Params) > 0 {
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return s.errorResponse(request.ID, errorCodeInvalidParams, "Invalid params.", err.Error())
		}
	}

	switch request.Method {
	case "initialize":
		return s.initialize(request.ID)
	case "authenticate":
		return s.authenticate(request.ID, params)
	case "session/new":
		return s.newSession(ctx, request.ID, params)
	case "session/list":
		return s.listSessions(request.ID)
	case "session/load":
		return s.loadSession(request.ID, params)
	case "session/prompt":
		return s.promptSession(ctx, request.ID, params, output)
	case "session/cancel":
		return s.cancelSession(ctx, request.ID, params)
	case "shutdown":
		return responseMessage{
			JSONRPC: jsonrpcVersion,
			ID:      request.ID,
			Result:  map[string]any{"ok": true},
		}
	default:
		return s.errorResponse(request.ID, errorCodeMethodNotFound, "Method not found.", request.Method)
	}
}

func (s *Server) initialize(id any) responseMessage {
	config := s.sink.Config()

	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Result: map[string]any{
			"protocolVersion": "0.1",
			"serverInfo": map[string]any{
				"name":    "xallet-plugin-acp",
				"version": "0.1.0",
			},
			"capabilities": map[string]any{
				"authMethods": []map[string]any{
					{
						"id":          "xallet_event_sink",
						"name":        "Xallet event sink",
						"description": "Optionally provide an event sink URL and bearer token. Xallet remains the session and task envelope owner.",
					},
				},
				"session": map[string]any{
					"new":    true,
					"list":   true,
					"load":   true,
					"prompt": true,
					"cancel": true,
				},
			},
			"metadata": map[string]any{
				"owner":            "xallet",
				"payloadSchema":    "xallet.acp.activity.v1",
				"defaultWorkspace": config.DefaultWorkspaceID,
				"eventSink":        config.EventSinkURL != "",
			},
		},
	}
}

func (s *Server) authenticate(id any, params map[string]any) responseMessage {
	config := s.sink.Config()

	if eventSinkURL := firstNonEmpty(stringValue(params["eventSinkUrl"]), stringValue(params["sinkUrl"]), stringValue(params["baseUrl"])); eventSinkURL != "" {
		config.EventSinkURL = eventSinkURL
	}
	if token := stringValue(params["token"]); token != "" {
		config.EventSinkToken = token
	}
	if sourceNodeID := stringValue(params["sourceNodeId"]); sourceNodeID != "" {
		config.SourceNodeID = sourceNodeID
	}
	if workspaceID := stringValue(params["workspaceId"]); workspaceID != "" {
		config.DefaultWorkspaceID = workspaceID
	}

	meta, _ := params["_meta"].(map[string]any)
	if meta != nil {
		if eventSinkURL := firstNonEmpty(stringValue(meta["eventSinkUrl"]), stringValue(meta["sinkUrl"]), stringValue(meta["baseUrl"])); eventSinkURL != "" {
			config.EventSinkURL = eventSinkURL
		}
		if token := stringValue(meta["token"]); token != "" {
			config.EventSinkToken = token
		}
		if sourceNodeID := stringValue(meta["sourceNodeId"]); sourceNodeID != "" {
			config.SourceNodeID = sourceNodeID
		}
		if workspaceID := stringValue(meta["workspaceId"]); workspaceID != "" {
			config.DefaultWorkspaceID = workspaceID
		}
	}

	s.sink.Configure(config)

	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Result: map[string]any{
			"authenticated": true,
			"config": map[string]any{
				"eventSinkConfigured": config.EventSinkURL != "",
				"sourceNodeId":        config.SourceNodeID,
				"workspaceId":         config.DefaultWorkspaceID,
			},
		},
	}
}

func (s *Server) newSession(ctx context.Context, id any, params map[string]any) responseMessage {
	config := s.sink.Config()
	now := time.Now().UTC()
	session := &sessionRecord{
		ID:          newID("ses"),
		Title:       firstNonEmpty(stringValue(params["title"]), stringValue(params["name"]), stringValue(params["description"]), config.SessionTitle, "ACP Session"),
		Purpose:     firstNonEmpty(stringValue(params["purpose"]), config.SessionPurpose, "execution"),
		WorkspaceID: firstNonEmpty(stringValue(params["workspaceId"]), stringValue(params["workspace_id"]), config.DefaultWorkspaceID),
		Status:      "open",
		Messages:    []chatMessage{},
		Metadata:    metadataFrom(params),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	s.mu.Lock()
	s.sessions[session.ID] = session
	s.mu.Unlock()

	if _, err := s.emit(ctx, "session.created", session, nil, nil, params); err != nil {
		return s.errorResponse(id, errorCodeInternal, "Failed to emit Xallet session payload.", err.Error())
	}

	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Result:  s.sessionResult(session),
	}
}

func (s *Server) listSessions(id any) responseMessage {
	s.mu.Lock()
	defer s.mu.Unlock()

	items := make([]map[string]any, 0, len(s.sessions))
	for _, session := range s.sessions {
		items = append(items, sessionItem(session))
	}

	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Result:  map[string]any{"sessions": items},
	}
}

func (s *Server) loadSession(id any, params map[string]any) responseMessage {
	sessionID := firstNonEmpty(stringValue(params["sessionId"]), stringValue(params["session_id"]), stringValue(params["id"]))
	if sessionID == "" {
		return s.errorResponse(id, errorCodeInvalidParams, "sessionId is required.", nil)
	}

	session, ok := s.findSession(sessionID)
	if !ok {
		return s.errorResponse(id, errorCodeInvalidParams, "Unknown session.", sessionID)
	}

	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Result:  s.sessionResult(session),
	}
}

func (s *Server) promptSession(ctx context.Context, id any, params map[string]any, output io.Writer) responseMessage {
	sessionID := firstNonEmpty(stringValue(params["sessionId"]), stringValue(params["session_id"]), stringValue(params["id"]))
	if sessionID == "" {
		return s.errorResponse(id, errorCodeInvalidParams, "sessionId is required.", nil)
	}

	prompt := resolvePromptText(params)
	if prompt == "" {
		return s.errorResponse(id, errorCodeInvalidParams, "Prompt text is required.", nil)
	}

	session, ok := s.findSession(sessionID)
	if !ok {
		return s.errorResponse(id, errorCodeInvalidParams, "Unknown session.", sessionID)
	}

	now := time.Now().UTC()
	task := &taskRecord{
		ID:          newID("tsk"),
		SessionID:   session.ID,
		WorkspaceID: session.WorkspaceID,
		State:       "working",
		Metadata:    map[string]any{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	message := chatMessage{
		ID:        newID("msg"),
		Role:      "user",
		Text:      prompt,
		CreatedAt: now,
		Metadata:  map[string]any{"taskId": task.ID},
	}

	s.mu.Lock()
	session.Messages = append(session.Messages, message)
	session.UpdatedAt = now
	s.tasks[task.ID] = task
	s.mu.Unlock()

	_ = s.writeNotification(output, "session/update", map[string]any{
		"sessionId": session.ID,
		"state":     "working",
		"taskId":    task.ID,
		"message":   "Xallet accepted the ACP prompt.",
	})

	result, err := s.emit(ctx, "session.prompted", session, task, &message, params)
	if err != nil {
		s.updateTask(task.ID, "failed", nil, map[string]any{"error": err.Error()})
		return s.errorResponse(id, errorCodeInternal, "Failed to emit Xallet prompt payload.", err.Error())
	}

	state := firstNonEmpty(result.State, "accepted")
	taskID := firstNonEmpty(result.TaskID, task.ID)
	s.updateTask(task.ID, state, result.Artifacts, result.Metadata)

	assistantText := result.Text
	if assistantText == "" {
		assistantText = "Xallet delivered the activity payload."
	}

	assistantMessage := chatMessage{
		ID:        newID("msg"),
		Role:      "assistant",
		Text:      assistantText,
		CreatedAt: time.Now().UTC(),
		Metadata: map[string]any{
			"taskId": taskID,
			"state":  state,
		},
	}

	s.mu.Lock()
	session.Messages = append(session.Messages, assistantMessage)
	session.UpdatedAt = assistantMessage.CreatedAt
	s.mu.Unlock()

	_ = s.writeNotification(output, "session/update", map[string]any{
		"sessionId": session.ID,
		"state":     state,
		"taskId":    taskID,
		"message":   "Xallet activity payload handled.",
	})

	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Result: map[string]any{
			"sessionId":  session.ID,
			"stopReason": firstNonEmpty(result.StopReason, "end_turn"),
			"message": map[string]any{
				"role": "assistant",
				"content": []map[string]any{
					{"type": "text", "text": assistantText},
				},
			},
			"metadata": map[string]any{
				"workspaceId": session.WorkspaceID,
				"taskId":      taskID,
				"state":       state,
				"raw":         result.Metadata,
			},
		},
	}
}

func (s *Server) cancelSession(ctx context.Context, id any, params map[string]any) responseMessage {
	sessionID := firstNonEmpty(stringValue(params["sessionId"]), stringValue(params["session_id"]), stringValue(params["id"]))
	if sessionID == "" {
		return s.errorResponse(id, errorCodeInvalidParams, "sessionId is required.", nil)
	}

	session, ok := s.findSession(sessionID)
	if !ok {
		return s.errorResponse(id, errorCodeInvalidParams, "Unknown session.", sessionID)
	}

	task := s.cancelOpenTask(sessionID)
	if task == nil {
		task = &taskRecord{
			ID:          newID("tsk"),
			SessionID:   session.ID,
			WorkspaceID: session.WorkspaceID,
			State:       "canceled",
			CreatedAt:   time.Now().UTC(),
			UpdatedAt:   time.Now().UTC(),
		}
	}

	if _, err := s.emit(ctx, "session.canceled", session, task, nil, params); err != nil {
		return s.errorResponse(id, errorCodeInternal, "Failed to emit Xallet cancellation payload.", err.Error())
	}

	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Result: map[string]any{
			"sessionId": session.ID,
			"cancelled": true,
			"taskId":    task.ID,
		},
	}
}

func (s *Server) emit(ctx context.Context, eventType string, session *sessionRecord, task *taskRecord, message *chatMessage, raw map[string]any) (*sink.ActivityResponse, error) {
	config := s.sink.Config()
	payload := sink.ActivityPayload{
		Schema:     "xallet.acp.activity.v1",
		ID:         newID("evt"),
		Type:       eventType,
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		Source: sink.ActivitySource{
			System:    "xallet",
			Bridge:    "xallet-plugin-acp",
			NodeID:    config.SourceNodeID,
			ClientID:  stringValue(raw["clientId"]),
			SubjectID: stringValue(raw["subjectId"]),
		},
		Session: sink.SessionPayload{
			ID:          session.ID,
			Title:       session.Title,
			Purpose:     session.Purpose,
			WorkspaceID: session.WorkspaceID,
			Metadata:    session.Metadata,
		},
		Raw: raw,
	}
	if task != nil {
		payload.Task = &sink.TaskPayload{ID: task.ID, State: task.State}
	}
	if message != nil {
		payload.Message = &sink.MessagePayload{Role: message.Role, Text: message.Text}
	}

	return s.sink.Emit(ctx, payload)
}

func (s *Server) findSession(sessionID string) (*sessionRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[sessionID]

	return session, ok
}

func (s *Server) updateTask(taskID string, state string, artifacts []any, metadata map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return
	}
	task.State = state
	task.Artifacts = artifacts
	task.Metadata = metadata
	task.UpdatedAt = time.Now().UTC()
}

func (s *Server) cancelOpenTask(sessionID string) *taskRecord {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, task := range s.tasks {
		if task.SessionID == sessionID && task.State != "completed" && task.State != "failed" && task.State != "canceled" {
			task.State = "canceled"
			task.UpdatedAt = time.Now().UTC()
			return task
		}
	}

	return nil
}

func (s *Server) sessionResult(session *sessionRecord) map[string]any {
	messages := make([]map[string]any, 0, len(session.Messages))
	for _, message := range session.Messages {
		messages = append(messages, map[string]any{
			"id":   message.ID,
			"role": message.Role,
			"content": []map[string]any{
				{"type": "text", "text": message.Text},
			},
			"metadata": map[string]any{
				"createdAt": message.CreatedAt.Format(time.RFC3339Nano),
				"raw":       message.Metadata,
			},
		})
	}

	return map[string]any{
		"sessionId": session.ID,
		"session": map[string]any{
			"id":     session.ID,
			"title":  session.Title,
			"status": session.Status,
		},
		"workspace": map[string]any{
			"id":   session.WorkspaceID,
			"type": "workspace",
		},
		"messages": messages,
		"metadata": session.Metadata,
	}
}

func sessionItem(session *sessionRecord) map[string]any {
	return map[string]any{
		"id":     session.ID,
		"title":  session.Title,
		"status": session.Status,
		"workspace": map[string]any{
			"id":   session.WorkspaceID,
			"type": "workspace",
		},
		"metadata": map[string]any{
			"purpose":   session.Purpose,
			"updatedAt": session.UpdatedAt.Format(time.RFC3339Nano),
		},
	}
}

func metadataFrom(params map[string]any) map[string]any {
	metadata, ok := params["metadata"].(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return metadata
}

func (s *Server) errorResponse(id any, code int, message string, data any) responseMessage {
	return responseMessage{
		JSONRPC: jsonrpcVersion,
		ID:      id,
		Error: &responseError{
			Code:    code,
			Message: message,
			Data:    data,
		},
	}
}

func (s *Server) writeResponse(output io.Writer, response responseMessage) error {
	return s.write(output, response)
}

func (s *Server) writeNotification(output io.Writer, method string, params any) error {
	return s.write(output, notificationMessage{
		JSONRPC: jsonrpcVersion,
		Method:  method,
		Params:  params,
	})
}

func (s *Server) write(output io.Writer, message any) error {
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}

	s.writerMu.Lock()
	defer s.writerMu.Unlock()

	if _, err := fmt.Fprintf(output, "Content-Length: %d\r\n\r\n", len(payload)); err != nil {
		return err
	}
	if _, err := output.Write(payload); err != nil {
		return err
	}

	return nil
}

func readMessage(reader *bufio.Reader) ([]byte, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}

	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return readMessage(reader)
	}

	if strings.HasPrefix(strings.ToLower(trimmed), "content-length:") {
		lengthValue := strings.TrimSpace(trimmed[len("Content-Length:"):])

		length, err := strconv.Atoi(lengthValue)
		if err != nil {
			return nil, fmt.Errorf("invalid content length: %w", err)
		}

		for {
			headerLine, err := reader.ReadString('\n')
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(headerLine) == "" {
				break
			}
		}

		payload := make([]byte, length)
		if _, err := io.ReadFull(reader, payload); err != nil {
			return nil, err
		}

		return payload, nil
	}

	return []byte(strings.TrimSpace(line)), nil
}

func resolvePromptText(params map[string]any) string {
	if prompt := stringValue(params["prompt"]); prompt != "" {
		return prompt
	}
	if input := stringValue(params["input"]); input != "" {
		return input
	}
	if text := stringValue(params["text"]); text != "" {
		return text
	}

	if content, ok := params["content"].([]any); ok {
		return contentBlocksToText(content)
	}

	if promptBlocks, ok := params["prompt"].([]any); ok {
		return contentBlocksToText(promptBlocks)
	}

	if message, ok := params["message"].(map[string]any); ok {
		if content, ok := message["content"].([]any); ok {
			return contentBlocksToText(content)
		}
	}

	if messages, ok := params["messages"].([]any); ok {
		for index := len(messages) - 1; index >= 0; index-- {
			entry, ok := messages[index].(map[string]any)
			if !ok {
				continue
			}

			if content, ok := entry["content"].([]any); ok {
				if text := contentBlocksToText(content); text != "" {
					return text
				}
			}
		}
	}

	return ""
}

func contentBlocksToText(blocks []any) string {
	parts := make([]string, 0)

	for _, block := range blocks {
		item, ok := block.(map[string]any)
		if !ok {
			continue
		}

		blockType := firstNonEmpty(stringValue(item["type"]), stringValue(item["kind"]))

		switch blockType {
		case "text":
			if text := stringValue(item["text"]); text != "" {
				parts = append(parts, text)
			}
		case "resource_link", "resource":
			uri := firstNonEmpty(stringValue(item["uri"]), stringValue(item["href"]))
			title := firstNonEmpty(stringValue(item["title"]), stringValue(item["name"]))
			switch {
			case title != "" && uri != "":
				parts = append(parts, title+": "+uri)
			case uri != "":
				parts = append(parts, uri)
			case title != "":
				parts = append(parts, title)
			}
		}
	}

	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}

func stringValue(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}

func newID(prefix string) string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}

	return prefix + "_" + hex.EncodeToString(raw[:])
}
