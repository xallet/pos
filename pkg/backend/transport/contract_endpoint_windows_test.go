//go:build windows

package transport_test

import (
	"fmt"
	"testing"
	"time"
)

func packageContractEndpoint(_ *testing.T) string {
	return fmt.Sprintf(`\\.\pipe\xallet-package-contract-%d`, time.Now().UnixNano())
}
