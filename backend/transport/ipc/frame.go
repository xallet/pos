package ipc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// decodeJSONLine reads exactly one bounded newline-delimited JSON frame. A
// fresh decoder can read beyond one value and lose bytes belonging to the next
// request on a persistent connection, so all persistent IPC protocols use this
// framing primitive instead.
func decodeJSONLine(reader *bufio.Reader, target any, protocol string) error {
	if reader == nil {
		return fmt.Errorf("%s reader is not configured", protocol)
	}
	message := make([]byte, 0, 1024)
	for {
		part, err := reader.ReadSlice('\n')
		message = append(message, part...)
		if len(message) > maxMessageBytes {
			return fmt.Errorf("%s message exceeds %d bytes", protocol, maxMessageBytes)
		}
		if err == nil {
			break
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return err
	}
	if len(bytes.TrimSpace(message)) == 0 {
		return fmt.Errorf("%s message is empty", protocol)
	}
	if err := json.Unmarshal(message, target); err != nil {
		return fmt.Errorf("decode %s message: %w", protocol, err)
	}
	return nil
}
