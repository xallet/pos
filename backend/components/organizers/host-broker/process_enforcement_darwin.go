//go:build darwin

package hostbroker

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

func platformProcessEnforcement(executable, workDir string) hostprotocol.ProcessEnforcement {
	// sandbox-exec is deprecated on modern macOS and its behavior depends on
	// the host launch context. Keep it disabled unless the operator has
	// explicitly tested and enabled this mechanism for the installed runtime.
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("XALLET_ENABLE_DARWIN_SANDBOX_EXEC")), "1") &&
		!strings.EqualFold(strings.TrimSpace(os.Getenv("XALLET_ENABLE_DARWIN_SANDBOX_EXEC")), "true") {
		return admissionOnlyProcessEnforcement("darwin", "sandbox-exec-disabled")
	}
	launcher, err := exec.LookPath("sandbox-exec")
	if err != nil || !sandboxExecAvailable(launcher) {
		return admissionOnlyProcessEnforcement("darwin", "sandbox-exec-unavailable")
	}
	return hostprotocol.ProcessEnforcement{
		Mode: hostprotocol.ProcessEnforcementOSSandbox, Platform: "darwin", Mechanism: "sandbox-exec",
		Launcher: launcher, LauncherArgs: []string{"-p", macOSProcessProfile(executable, workDir)},
	}
}

var sandboxProbe struct {
	sync.Once
	available bool
}

func sandboxExecAvailable(launcher string) bool {
	sandboxProbe.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		profile := macOSProcessProfile("/usr/bin/true", "")
		sandboxProbe.available = exec.CommandContext(ctx, launcher, "-p", profile, "/usr/bin/true").Run() == nil
	})
	return sandboxProbe.available
}

func macOSProcessProfile(executable, workDir string) string {
	parts := []string{
		"(version 1)",
		"(deny default)",
		"(allow process-fork)",
		"(allow signal (target self))",
		"(allow sysctl-read)",
		"(allow file-read-metadata)",
		"(allow file-read* (subpath " + strconv.Quote("/System") + "))",
		"(allow file-read* (subpath " + strconv.Quote("/usr") + "))",
		"(allow file-read* (subpath " + strconv.Quote("/bin") + "))",
		"(allow file-read* (subpath " + strconv.Quote("/sbin") + "))",
		"(allow file-read* (subpath " + strconv.Quote("/Library") + "))",
		"(allow file-read* (subpath " + strconv.Quote("/private/etc") + "))",
		"(allow file-read* (literal " + strconv.Quote(executable) + "))",
		"(allow process-exec (literal " + strconv.Quote(executable) + "))",
	}
	if strings.TrimSpace(workDir) != "" {
		parts = append(parts, "(allow file-read* (subpath "+strconv.Quote(workDir)+"))")
	}
	return strings.Join(parts, " ")
}

func admissionOnlyProcessEnforcement(platform, mechanism string) hostprotocol.ProcessEnforcement {
	return hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: platform, Mechanism: mechanism}
}
