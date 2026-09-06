//go:build !windows

package hostexec

import (
	"errors"
	"os"
)

func AttachProcess(*os.Process) (func(), error) {
	return nil, errors.New("Windows Job Object enforcement is unavailable on this platform")
}
