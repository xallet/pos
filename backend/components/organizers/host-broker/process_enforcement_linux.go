//go:build linux

package hostbroker

import (
	"context"
	"os/exec"
	"sync"
	"time"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

var bubblewrapProbe struct {
	sync.Once
	available bool
}

// bubblewrap provides a user-scoped mount and network namespace boundary. It
// is optional because many minimal Linux installations do not ship it; in
// that case the broker reports admission-only instead of pretending that a
// normal exec is isolated.
func platformProcessEnforcement(_, workDir string) hostprotocol.ProcessEnforcement {
	launcher, err := exec.LookPath("bwrap")
	if err != nil || !bubblewrapAvailable(launcher) {
		return admissionOnlyProcessEnforcement("linux", "bubblewrap-unavailable")
	}
	args := []string{"--die-with-parent", "--new-session", "--unshare-net", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp"}
	if workDir != "" {
		args = append(args, "--bind", workDir, workDir, "--chdir", workDir)
	}
	args = append(args, "--")
	return hostprotocol.ProcessEnforcement{
		Mode: hostprotocol.ProcessEnforcementOSSandbox, Platform: "linux", Mechanism: "bubblewrap",
		Launcher: launcher, LauncherArgs: args,
	}
}

func bubblewrapAvailable(launcher string) bool {
	bubblewrapProbe.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		bubblewrapProbe.available = exec.CommandContext(ctx, launcher,
			"--die-with-parent", "--new-session", "--unshare-net",
			"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
			"--tmpfs", "/tmp", "--", "/bin/true",
		).Run() == nil
	})
	return bubblewrapProbe.available
}

func admissionOnlyProcessEnforcement(platform, mechanism string) hostprotocol.ProcessEnforcement {
	return hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: platform, Mechanism: mechanism}
}
