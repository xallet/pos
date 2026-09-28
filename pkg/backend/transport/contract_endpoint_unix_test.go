//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package transport_test

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func packageContractEndpoint(_ *testing.T) string {
	return fmt.Sprintf("%s/xallet-package-contract-%d.sock", os.TempDir(), time.Now().UnixNano())
}
