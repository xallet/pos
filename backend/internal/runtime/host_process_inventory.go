package runtime

import (
	"context"
	"time"

	"github.com/akive/xallet/backend/sdk/processprobe"
)

// observeComputerProcesses is the development-only fallback for the Process
// Observer Organizer Package. Native process listing and PID parsing stay in
// the public Process Probe SDK; the runtime receives only count and status.
func observeComputerProcesses(ctx context.Context) ComputerProcessObservation {
	observedAt := time.Now().UTC()
	value := processprobe.New(processprobe.Config{}).Observe(ctx)
	return ComputerProcessObservation{Status: value.Status, Count: value.Count, ObservedAt: observedAt}
}
