// Package activation defines the provider-neutral contract for making an
// installed Package-backed execution environment ready for work. Provider
// commands and native paths remain inside the selected Manager Package.
package activation

import (
	"fmt"
	"strings"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

const Version = "xallet.package.activation.v1"

type Operation string

const (
	OperationObserve  Operation = "observe"
	OperationPlan     Operation = "plan"
	OperationActivate Operation = "activate"
)

type Request struct {
	Protocol   string    `json:"protocol"`
	RequestID  string    `json:"requestId"`
	Operation  Operation `json:"operation"`
	Capability string    `json:"capability"`
	RuntimeID  string    `json:"runtimeId,omitempty"`
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported Package activation protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Package activation request id is required")
	}
	switch request.Operation {
	case OperationObserve, OperationPlan, OperationActivate:
	default:
		return fmt.Errorf("unsupported Package activation operation %q", request.Operation)
	}
	if strings.TrimSpace(request.Capability) == "" {
		return fmt.Errorf("Package activation capability is required")
	}
	return nil
}

type Status string

const (
	StatusNotInstalled Status = "not-installed"
	StatusInstalled    Status = "installed"
	StatusActivating   Status = "activating"
	StatusReady        Status = "ready"
	StatusFailed       Status = "failed"
)

// Observation is safe to persist in the Computer graph or an Operation. It
// deliberately excludes native command output, application paths, sockets,
// and provider identifiers.
type Observation struct {
	ProviderID   string   `json:"providerId"`
	RuntimeID    string   `json:"runtimeId,omitempty"`
	Status       Status   `json:"status"`
	Installed    bool     `json:"installed"`
	Ready        bool     `json:"ready"`
	Priority     int      `json:"priority,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	Message      string   `json:"message,omitempty"`
}

func (observation Observation) Validate() error {
	if strings.TrimSpace(observation.ProviderID) == "" {
		return fmt.Errorf("Package activation observation requires provider id")
	}
	switch observation.Status {
	case StatusNotInstalled, StatusInstalled, StatusActivating, StatusReady, StatusFailed:
	default:
		return fmt.Errorf("unsupported Package activation status %q", observation.Status)
	}
	if observation.Ready && (!observation.Installed || observation.Status != StatusReady) {
		return fmt.Errorf("ready Package activation observation must be installed and ready")
	}
	return nil
}

type Plan struct {
	ProviderID string                     `json:"providerId"`
	RuntimeID  string                     `json:"runtimeId,omitempty"`
	Capability string                     `json:"capability"`
	Process    hostprotocol.ProcessIntent `json:"process"`
	TimeoutSec int                        `json:"timeoutSeconds,omitempty"`
}

func (plan Plan) Validate() error {
	if strings.TrimSpace(plan.ProviderID) == "" || strings.TrimSpace(plan.Capability) == "" {
		return fmt.Errorf("Package activation plan requires provider and capability")
	}
	return plan.Process.Validate()
}

type Response struct {
	Protocol    string      `json:"protocol"`
	RequestID   string      `json:"requestId"`
	Observation Observation `json:"observation"`
	Plan        *Plan       `json:"plan,omitempty"`
}

func (response Response) Validate(request Request) error {
	if response.Protocol != Version || response.RequestID != request.RequestID {
		return fmt.Errorf("Package activation response does not match its request")
	}
	if err := response.Observation.Validate(); err != nil {
		return err
	}
	if request.Operation == OperationPlan {
		if response.Plan == nil {
			return fmt.Errorf("Package activation plan response requires a plan")
		}
		return response.Plan.Validate()
	}
	if response.Plan != nil {
		return fmt.Errorf("Package activation response includes an unexpected plan")
	}
	return nil
}
