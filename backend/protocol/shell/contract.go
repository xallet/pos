// Package shell defines the typed boundary for host shell operations owned by
// the Shell Organizer Package.
package shell

import (
	"fmt"
	"strings"
)

const Version = "xallet.shell.v1"

const OperationProbe = "probe"

type Request struct {
	Protocol   string   `json:"protocol"`
	RequestID  string   `json:"requestId"`
	Operation  string   `json:"operation"`
	WorkingDir string   `json:"workingDir,omitempty"`
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
}

type Response struct {
	Protocol  string `json:"protocol"`
	RequestID string `json:"requestId"`
	OK        bool   `json:"ok"`
	Healthy   bool   `json:"healthy"`
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
}

func NewRequest(requestID, workingDir, command string, args ...string) Request {
	return Request{
		Protocol: Version, RequestID: requestID, Operation: OperationProbe,
		WorkingDir: workingDir, Command: command, Args: append([]string(nil), args...),
	}
}

func (r Request) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported shell protocol %q", r.Protocol)
	}
	if strings.TrimSpace(r.RequestID) == "" {
		return fmt.Errorf("shell request id is required")
	}
	if r.Operation != OperationProbe {
		return fmt.Errorf("unsupported shell operation %q", r.Operation)
	}
	if strings.TrimSpace(r.Command) == "" {
		return fmt.Errorf("shell command is required")
	}
	return nil
}

func (r Response) Validate() error {
	if r.Protocol != Version {
		return fmt.Errorf("unsupported shell response protocol %q", r.Protocol)
	}
	if r.RequestID == "" {
		return fmt.Errorf("shell response request id is required")
	}
	return nil
}
