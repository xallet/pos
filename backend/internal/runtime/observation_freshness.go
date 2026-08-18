package runtime

import "time"

// maxObservedClockSkew tolerates ordinary clock differences between trusted
// Computers without allowing a future-dated peer observation to remain fresh
// forever. Observations beyond this bound are invalid for placement, recovery,
// and live-context decisions.
const maxObservedClockSkew = time.Minute

func observedAtFresh(observedAt, now time.Time, maximumAge time.Duration) bool {
	return !observedAt.IsZero() &&
		!observedAt.After(now.Add(maxObservedClockSkew)) &&
		now.Sub(observedAt) <= maximumAge
}

func observedAtTooFarFuture(observedAt, now time.Time) bool {
	return !observedAt.IsZero() && observedAt.After(now.Add(maxObservedClockSkew))
}

func runtimeInventoryObservedFresh(observedAt, now time.Time) bool {
	return observedAtFresh(observedAt, now, runtimeInventoryFreshness)
}

func browserContextObservedFresh(observedAt, now time.Time) bool {
	return observedAtFresh(observedAt, now, browserContextFreshFor)
}
