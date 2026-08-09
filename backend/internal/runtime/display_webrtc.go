package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

type WebRTCSignalingProvider interface {
	SignalWebRTC(context.Context, string, display.WebRTCSignalingMessage) ([]display.WebRTCSignalingMessage, error)
}

func (s *Server) enqueueWebRTCMessage(ctx context.Context, message display.WebRTCSignalingMessage) error {
	if err := message.Validate(); err != nil {
		return err
	}
	s.viewerMu.Lock()
	session, exists := s.displayViewers[message.SessionID]
	provider := s.displayWebRTCProvider
	s.viewerMu.Unlock()
	if !exists {
		return fmt.Errorf("display viewer session %s was not found", message.SessionID)
	}
	if message.SentAt.IsZero() {
		message.SentAt = nowUTC()
	}
	if message.Type == display.WebRTCHeartbeat {
		return nil
	}
	if provider != nil && session.Transport == display.TransportWebRTC {
		if instanceID := strings.TrimSpace(session.ProviderInstanceID); instanceID != "" {
			messages, err := provider.SignalWebRTC(ctx, instanceID, message)
			if err != nil {
				return fmt.Errorf("forward WebRTC signaling to provider: %w", err)
			}
			if len(messages) > 0 {
				s.signalingMu.Lock()
				if s.signalingQueues == nil {
					s.signalingQueues = map[string][]display.WebRTCSignalingMessage{}
				}
				s.signalingQueues[message.SessionID] = append(s.signalingQueues[message.SessionID], messages...)
				s.signalingMu.Unlock()
			}
			return nil
		}
	}
	s.signalingMu.Lock()
	if s.signalingQueues == nil {
		s.signalingQueues = map[string][]display.WebRTCSignalingMessage{}
	}
	s.signalingQueues[message.SessionID] = append(s.signalingQueues[message.SessionID], message)
	s.signalingMu.Unlock()
	return nil
}

func (s *Server) dequeueWebRTCMessages(sessionID string, limit int) []display.WebRTCSignalingMessage {
	s.signalingMu.Lock()
	defer s.signalingMu.Unlock()
	queue := s.signalingQueues[sessionID]
	if limit < 1 || limit > 100 {
		limit = 100
	}
	if len(queue) > limit {
		queue, s.signalingQueues[sessionID] = queue[:limit], queue[limit:]
	} else {
		delete(s.signalingQueues, sessionID)
	}
	return append([]display.WebRTCSignalingMessage(nil), queue...)
}

var nowUTC = func() time.Time { return time.Now().UTC() }
