//go:build !windows

package runtime

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockRuntimeFile(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func unlockRuntimeFile(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}
