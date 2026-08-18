package runtime

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// observeComputerProcesses records only a process count and outcome. A raw
// process listing would expose application names, PIDs, parents, and paths in
// the replicated Computer record, none of which are needed for placement or
// Pocket reconciliation.
func observeComputerProcesses(ctx context.Context) ComputerProcessObservation {
	now := time.Now().UTC()
	if runtime.GOOS == "windows" {
		return ComputerProcessObservation{Status: "unsupported", ObservedAt: now}
	}
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=").Output()
	if err != nil {
		status := "unavailable"
		if ctx != nil && ctx.Err() == context.DeadlineExceeded {
			status = "timed-out"
		}
		return ComputerProcessObservation{Status: status, ObservedAt: now}
	}
	count := 0
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 1 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		count++
	}
	return ComputerProcessObservation{Status: "complete", Count: count, ObservedAt: now}
}
