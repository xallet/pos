// Package session provides a lightweight Redis-backed store for staging
// pending sessions keyed by provider handle until a location arrives.
package session

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

type State struct {
	UserID      string `json:"user_id"`
	HasLocation bool   `json:"has_location"`
}

type Store struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewStore(redisURL string, ttl time.Duration) (*Store, error) {
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	return &Store{
		rdb: redis.NewClient(opt),
		ttl: ttl,
	}, nil
}

func (s *Store) SetPending(ctx context.Context, handle string, userID string) error {
	return s.SetState(ctx, handle, State{UserID: userID, HasLocation: false})
}

func (s *Store) GetPending(ctx context.Context, handle string) (string, error) {
	if s == nil {
		return "", nil
	}
	val, err := s.rdb.Get(ctx, s.key(handle)).Result()
	if err != nil {
		return "", err
	}
	var st State
	if err := json.Unmarshal([]byte(val), &st); err != nil {
		return "", err
	}
	return st.UserID, nil
}

// SetState stores a full session state (user + location flag) for a handle.
func (s *Store) SetState(ctx context.Context, handle string, st State) error {
	if s == nil {
		return nil
	}
	payload, _ := json.Marshal(st)
	return s.rdb.Set(ctx, s.key(handle), payload, s.ttl).Err()
}

// GetState retrieves a session state for a handle.
func (s *Store) GetState(ctx context.Context, handle string) (State, error) {
	if s == nil {
		return State{}, nil
	}
	val, err := s.rdb.Get(ctx, s.key(handle)).Result()
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal([]byte(val), &st); err != nil {
		return State{}, err
	}
	return st, nil
}

func (s *Store) Clear(ctx context.Context, handle string) {
	if s == nil {
		return
	}
	_ = s.rdb.Del(ctx, s.key(handle)).Err()
}

func (s *Store) key(handle string) string {
	return "session:pending:" + handle
}

// IsAlreadyProcessing checks if a message ID is already being processed by
// attempting to set a short-lived lock key in Redis.
// It returns true if the key already existed, indicating the message is a duplicate.
func (s *Store) IsAlreadyProcessing(ctx context.Context, messageID string, ttl time.Duration) (bool, error) {
	if s == nil {
		return false, nil
	}
	// The lock key is prefixed to avoid collisions with other keys.
	key := "processing:" + messageID
	// SetNX will only set the key if it does not already exist.
	// It returns true if the key was set, false if it already existed.
	wasSet, err := s.rdb.SetNX(ctx, key, "1", ttl).Result()
	if err != nil {
		return false, err // An actual error occurred.
	}
	// If the key was set (wasSet=true), it means this is the first time we've seen this message ID.
	// In this case, it's not a duplicate, so we return false.
	// If the key was NOT set (wasSet=false), it means the lock already existed, so it IS a duplicate.
	// In this case, we return true.
	return !wasSet, nil
}
