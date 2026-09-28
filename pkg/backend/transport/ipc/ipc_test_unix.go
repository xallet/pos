//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package ipc

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func testEndpoint(*testing.T) string {
	return fmt.Sprintf("%s/xallet-ipc-%d.sock", os.TempDir(), time.Now().UnixNano())
}
