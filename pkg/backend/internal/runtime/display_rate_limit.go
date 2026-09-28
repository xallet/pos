package runtime

import "time"

type displayRateWindow struct {
	Started time.Time
	Count   int
}

func (s *Server) allowDisplayOperation(surfaceID, operation string, limit int) bool {
	now := time.Now().UTC()
	key := surfaceID + ":" + operation
	s.displayRateMu.Lock()
	defer s.displayRateMu.Unlock()
	window := s.displayRate[key]
	if window.Started.IsZero() || now.Sub(window.Started) >= time.Minute {
		window = displayRateWindow{Started: now}
	}
	if window.Count >= limit {
		s.displayRate[key] = window
		return false
	}
	window.Count++
	s.displayRate[key] = window
	return true
}
