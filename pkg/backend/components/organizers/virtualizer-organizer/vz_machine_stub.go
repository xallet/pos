//go:build !darwin || !cgo

package virtualizerorganizer

import (
	"context"
	"fmt"

	virtualizerprotocol "github.com/xallet/xallet/protocol/virtualizer"
)

func startVZMachine(context.Context, virtualizerprotocol.Request) (RunningMachine, error) {
	return nil, fmt.Errorf("Apple Virtualization.framework is unavailable in this Package build")
}
