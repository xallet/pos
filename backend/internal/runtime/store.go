package runtime

import (
	"fmt"
	"sync"
	"time"
)

type Store struct {
	host   HostKind
	mu     sync.RWMutex
	states map[string]State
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
	return &Store{host: host, states: states}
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
