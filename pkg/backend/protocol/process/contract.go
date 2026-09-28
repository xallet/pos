// Package process defines provider-neutral contracts for host process
// observation and Worker-owned process lifecycle. Native process handles and
// command output stay inside the selected Package.
package process

import (
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.process.v1"

type Operation string

const (
	OperationObserve Operation = "observe"
	OperationStart   Operation = "start"
	OperationStatus  Operation = "status"
	OperationStop    Operation = "stop"
)

type Request struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
}

type Response struct {
	Protocol   string    `json:"protocol"`
	RequestID  string    `json:"requestId"`
	OK         bool      `json:"ok"`
	Error      string    `json:"error,omitempty"`
	Status     string    `json:"status,omitempty"`
	Count      int       `json:"count,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
}

// LifecycleRequest is the typed intent used by a Worker Package that owns a
// native long-running process. The plugin envelope remains authoritative for
// Package, Worker, approval, working-directory, command, and argument
// identity; this contract is the typed lifecycle payload returned by that
// Package.
type LifecycleRequest struct {
	Protocol  string    `json:"protocol"`
	RequestID string    `json:"requestId"`
	Operation Operation `json:"operation"`
	LoadID    string    `json:"loadId,omitempty"`
	WorkerID  string    `json:"workerId,omitempty"`
}

// LifecycleResponse is deliberately limited to safe lifecycle identity and
// state. stdout, stderr, host paths, and command details never appear here.
type LifecycleResponse struct {
	Protocol   string    `json:"protocol"`
	RequestID  string    `json:"requestId"`
	OK         bool      `json:"ok"`
	Error      string    `json:"error,omitempty"`
	Status     string    `json:"status,omitempty"`
	PID        int       `json:"pid,omitempty"`
	Identity   string    `json:"identity,omitempty"`
	Alive      bool      `json:"alive,omitempty"`
	Exited     bool      `json:"exited,omitempty"`
	ExitCode   *int      `json:"exitCode,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
}

func NewRequest(requestID string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID)}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported process protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("process request id is required")
	}
	return nil
}

func NewLifecycleRequest(requestID string, operation Operation) LifecycleRequest {
	return LifecycleRequest{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: operation}
}

func (request LifecycleRequest) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported process protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("process lifecycle request id is required")
	}
	switch request.Operation {
	case OperationObserve, OperationStart, OperationStatus, OperationStop:
		return nil
	default:
		return fmt.Errorf("unsupported process lifecycle operation %q", request.Operation)
	}
}
