package assistant

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Store struct {
	rdb     *redis.Client
	ttl     time.Duration
	history int
}

func NewStore(redisURL string, ttl time.Duration, history int) (*Store, error) {
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	return &Store{
		rdb:     redis.NewClient(opt),
		ttl:     ttl,
		history: history,
	}, nil
}

func (s *Store) AddMessage(ctx context.Context, handle string, msg Message) {
	if s == nil {
		return
	}
	key := s.key(handle)
	payload, _ := json.Marshal(msg)
	pipe := s.rdb.TxPipeline()
	pipe.RPush(ctx, key, payload)
	if s.history > 0 {
		pipe.LTrim(ctx, key, int64(-s.history), -1)
	}
	pipe.Expire(ctx, key, s.ttl)
	_, _ = pipe.Exec(ctx)
}

func (s *Store) History(ctx context.Context, handle string) []Message {
	if s == nil {
		return nil
	}
	raw, err := s.rdb.LRange(ctx, s.key(handle), 0, -1).Result()
	if err != nil {
		return nil
	}
	var msgs []Message
	for _, r := range raw {
		var m Message
		if err := json.Unmarshal([]byte(r), &m); err == nil {
			msgs = append(msgs, m)
		}
	}
	return msgs
}

func (s *Store) Clear(ctx context.Context, handle string) {
	if s == nil {
		return
	}
	_ = s.rdb.Del(ctx, s.key(handle)).Err()
}

func (s *Store) key(handle string) string {
	return "assistant:history:" + handle
}
