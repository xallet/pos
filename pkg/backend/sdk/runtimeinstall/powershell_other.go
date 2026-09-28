//go:build !windows

package runtimeinstall

import "errors"

func nativePowerShellPath() (string, error) {
	return "", errors.New("Windows service manager is unavailable on this host")
}
