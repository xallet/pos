package extension

import (
	"encoding/json"
	"fmt"
)

// IPCVersion is the local, persistent process transport for platform
// extensions. It is distinct from the Package plugin protocol: extensions
// contribute to the Kernel and never acquire Package graph authority.
const IPCVersion = "xallet.extension.ipc.v1"

const (
	IPCHandshake = "handshake"
	IPCHealth    = "health"
	IPCDrain     = "drain"
	IPCInvoke    = "invoke"
)

type IPCRequest struct {
	Protocol   string          `json:"protocol"`
	RequestID  string          `json:"requestId"`
	Operation  string          `json:"operation"`
	Descriptor Descriptor      `json:"descriptor,omitempty"`
	Invocation *Invocation     `json:"invocation,omitempty"`
	Config     json.RawMessage `json:"config,omitempty"`
}

type IPCResponse struct {
	Protocol   string          `json:"protocol"`
	RequestID  string          `json:"requestId"`
	OK         bool            `json:"ok"`
	Descriptor Descriptor      `json:"descriptor,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Error      string          `json:"error,omitempty"`
}

func (r IPCRequest) Validate() error {
	if r.Protocol != IPCVersion || !identifier(r.RequestID) {
		return fmt.Errorf("invalid extension IPC request")
	}
	switch r.Operation {
	case IPCHandshake:
		if len(r.Config) > 0 && !json.Valid(r.Config) {
			return fmt.Errorf("extension IPC config must be JSON")
		}
	case IPCHealth, IPCDrain:
	case IPCInvoke:
		if r.Invocation == nil {
			return fmt.Errorf("extension IPC invocation is required")
		}
		if err := r.Invocation.Validate(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported extension IPC operation %q", r.Operation)
	}
	return nil
}

func (r IPCResponse) Validate(request IPCRequest) error {
	if r.Protocol != IPCVersion || r.RequestID != request.RequestID || (r.OK && r.Error != "") || (!r.OK && r.Error == "") || (len(r.Payload) > 0 && !json.Valid(r.Payload)) {
		return fmt.Errorf("invalid extension IPC response")
	}
	if request.Operation == IPCHandshake && r.OK {
		return r.Descriptor.Validate()
	}
	return nil
}
