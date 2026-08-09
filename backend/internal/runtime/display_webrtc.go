package runtime

import (
	"fmt"
	"sync"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

func (s *Server) enqueueWebRTCMessage(message display.WebRTCSignalingMessage) error {
	if err := message.Validate(); err != nil {
		return err
	}
	s.viewerMu.Lock()
	_, exists := s.displayViewers[message.SessionID]
	s.viewerMu.Unlock()
	if !exists {
		return fmt.Errorf("display viewer session %s was not found", message.SessionID)
	}
	s.signalingMu.Lock()
	if s.signalingQueues == nil {
		s.signalingQueues = map[string][]display.WebRTCSignalingMessage{}
	}
	if message.SentAt.IsZero() {
		message.SentAt = nowUTC()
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
