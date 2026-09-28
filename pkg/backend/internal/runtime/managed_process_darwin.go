//go:build darwin

package runtime

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func managedProcessIdentity(pid int) (string, error) {
	process, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return "", err
	}
	started := process.Proc.P_starttime
	return fmt.Sprintf("%d:%d:%d", pid, started.Sec, started.Usec), nil
}
