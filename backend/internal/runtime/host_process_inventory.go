package runtime

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// discoverHostRuntimeObjects provides a portable baseline. Platform adapters
// can enrich this with VM/container metadata while retaining these identities.
func discoverHostRuntimeObjects(ctx context.Context) []HostRuntimeObject {
	if runtime.GOOS == "windows" {
		return nil
	}
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,comm=,state=").Output()
	if err != nil {
		return nil
	}
	now := time.Now().UTC()
	objects := make([]HostRuntimeObject, 0)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, errPID := strconv.Atoi(fields[0])
		ppid, errPPID := strconv.Atoi(fields[1])
		if errPID != nil || errPPID != nil || pid <= 0 {
			continue
		}
		objects = append(objects, HostRuntimeObject{
			Schema: "xallet.runtime.object.v1", ID: fmt.Sprintf("layer:%d", pid), Kind: HostRuntimeKindLayer, Name: fields[2],
			PID: pid, ParentID: fmt.Sprintf("layer:%d", ppid), Status: fields[3],
			Source: "host", Ownership: "observed", ObservedAt: now,
		})
	}
	return objects
}
