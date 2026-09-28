//go:build windows

package ipc

import (
	"fmt"
	"testing"
	"time"
)

func testEndpoint(*testing.T) string {
	return fmt.Sprintf(`\\.\pipe\xallet-ipc-%d`, time.Now().UnixNano())
}
