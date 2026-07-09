package runtime

import (
	"fmt"
	"sync"
	"time"
)

type Store struct {
	host     HostKind
	mu       sync.RWMutex
	states   map[string]State
	events   []ChannelEvent
	eventSeq int64
}

func NewStore(host HostKind, catalog Catalog) *Store {
	states := make(map[string]State)
	now := time.Now().UTC()
	for _, workload := range catalog.List() {
		status := StatusStopped
		if target, ok := workload.Hosts[host]; !ok || !target.Enabled {
			status = StatusUnsupported
		}
		states[workload.ID] = State{
			WorkloadID: workload.ID,
			Host:       host,
			Status:     status,
			Logs:       []string{},
			UpdatedAt:  now,
		}
	}
	return &Store{host: host, states: states, events: []ChannelEvent{}}
}

func (s *Store) List() []State {
	s.mu.RLock()
	defer s.mu.RUnlock()

	states := make([]State, 0, len(s.states))
	for _, state := range s.states {
		states = append(states, cloneState(state))
	}
	return states
}

func (s *Store) Get(workloadID string) (State, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	state, ok := s.states[workloadID]
	return cloneState(state), ok
}

func (s *Store) SetStatus(workloadID string, status WorkloadStatus, message string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(workloadID)
	state.Status = status
	state.Message = message
	state.UpdatedAt = time.Now().UTC()
	s.states[workloadID] = state
	return cloneState(state)
}

func (s *Store) AppendLog(workloadID string, format string, args ...any) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(workloadID)
	state.Logs = append(state.Logs, fmt.Sprintf(format, args...))
	if len(state.Logs) > 500 {
		state.Logs = state.Logs[len(state.Logs)-500:]
	}
	state.UpdatedAt = time.Now().UTC()
	s.states[workloadID] = state
	return cloneState(state)
}

func (s *Store) IngestEvent(input ChannelEventInput) ChannelEvent {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.eventSeq++
	receivedAt := input.ReceivedAt
	if receivedAt.IsZero() {
		receivedAt = time.Now().UTC()
	}
	eventType := input.EventType
	if eventType == "" {
		eventType = "message"
	}
	id := input.ID
	if id == "" {
		id = fmt.Sprintf("evt_%d_%06d", receivedAt.UnixNano(), s.eventSeq)
	}

	event := ChannelEvent{
		ID:                id,
		AdapterID:         input.AdapterID,
		Provider:          input.Provider,
		ProviderAccountID: input.ProviderAccountID,
		ChannelID:         input.ChannelID,
		ChannelName:       input.ChannelName,
		SenderID:          input.SenderID,
		SenderName:        input.SenderName,
		EventType:         eventType,
		Text:              input.Text,
		Payload:           clonePayload(input.Payload),
		ReceivedAt:        receivedAt,
	}
	s.events = append([]ChannelEvent{event}, s.events...)
	if len(s.events) > 1000 {
		s.events = s.events[:1000]
	}
	return cloneEvent(event)
}

func (s *Store) ListEvents(limit int) []ChannelEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 || limit > len(s.events) {
		limit = len(s.events)
	}
	events := make([]ChannelEvent, 0, limit)
	for _, event := range s.events[:limit] {
		events = append(events, cloneEvent(event))
	}
	return events
}

func (s *Store) ensure(workloadID string) State {
	state, ok := s.states[workloadID]
	if !ok {
		state = State{
			WorkloadID: workloadID,
			Host:       s.host,
			Status:     StatusStopped,
			Logs:       []string{},
			UpdatedAt:  time.Now().UTC(),
		}
	}
	return state
}

func cloneState(state State) State {
	state.Logs = append([]string(nil), state.Logs...)
	return state
}

func cloneEvent(event ChannelEvent) ChannelEvent {
	event.Payload = clonePayload(event.Payload)
	return event
}

func clonePayload(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	next := make(map[string]any, len(payload))
	for key, value := range payload {
		next[key] = value
	}
	return next
}
