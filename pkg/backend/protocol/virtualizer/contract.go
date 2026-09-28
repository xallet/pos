// Package virtualizer defines the provider-neutral lifecycle contract for an
// Organizer Package that executes declared virtualizer actions.
package virtualizer

import (
	"fmt"
	"strings"
)

const Version = "xallet.virtualizer.v1"

type Operation string

const (
	OperationDeploy          Operation = "deploy"
	OperationRemove          Operation = "remove"
	OperationDiskCreate      Operation = "disk.create"
	OperationDiskDelete      Operation = "disk.delete"
	OperationDiskInfo        Operation = "disk.info"
	OperationDiskResize      Operation = "disk.resize"
	OperationSnapshotCreate  Operation = "snapshot.create"
	OperationSnapshotList    Operation = "snapshot.list"
	OperationSnapshotRestore Operation = "snapshot.restore"
	OperationMachineStart    Operation = "machine.start"
	OperationMachineStop     Operation = "machine.stop"
	OperationMachineStatus   Operation = "machine.status"
)

// Request carries lifecycle intent. Environment values are deliberately not
// represented here; the selected Package receives host-only environment from
// the process boundary.
type Request struct {
	Protocol            string              `json:"protocol"`
	RequestID           string              `json:"requestId"`
	Operation           Operation           `json:"operation"`
	Provider            string              `json:"provider,omitempty"`
	Project             string              `json:"project,omitempty"`
	Hypervisor          string              `json:"hypervisor,omitempty"`
	Image               string              `json:"image,omitempty"`
	OneShot             bool                `json:"oneShot,omitempty"`
	WorkingDir          string              `json:"workingDir,omitempty"`
	Command             string              `json:"command,omitempty"`
	Args                []string            `json:"args,omitempty"`
	RemoveCommand       string              `json:"removeCommand,omitempty"`
	RemoveArgs          []string            `json:"removeArgs,omitempty"`
	EnvironmentKeys     []string            `json:"environmentKeys,omitempty"`
	DiskPath            string              `json:"diskPath,omitempty"`
	DiskFormat          string              `json:"diskFormat,omitempty"`
	DiskSize            string              `json:"diskSize,omitempty"`
	SnapshotName        string              `json:"snapshotName,omitempty"`
	Retention           int                 `json:"retention,omitempty"`
	LoadID              string              `json:"loadId,omitempty"`
	MachineID           string              `json:"machineId,omitempty"`
	Graphics            string              `json:"graphics,omitempty"`
	CPUs                string              `json:"cpus,omitempty"`
	Memory              string              `json:"memory,omitempty"`
	GuestEnrollmentPath string              `json:"guestEnrollmentPath,omitempty"`
	Endpoints           map[string]Endpoint `json:"endpoints,omitempty"`
}

// Endpoint is the provider-neutral host/guest port mapping used by a local
// virtual machine. The Organizer Package translates it into hypervisor-native
// networking arguments.
type Endpoint struct {
	Target    int `json:"target,omitempty"`
	Published int `json:"published,omitempty"`
}

type Response struct {
	Protocol       string   `json:"protocol"`
	RequestID      string   `json:"requestId"`
	OK             bool     `json:"ok"`
	Error          string   `json:"error,omitempty"`
	Accepted       bool     `json:"accepted,omitempty"`
	Completed      bool     `json:"completed,omitempty"`
	Message        string   `json:"message,omitempty"`
	Created        bool     `json:"created,omitempty"`
	UsageBytes     int64    `json:"usageBytes,omitempty"`
	UsageAvailable bool     `json:"usageAvailable,omitempty"`
	Snapshots      []string `json:"snapshots,omitempty"`
	MachineID      string   `json:"machineId,omitempty"`
	PID            int      `json:"pid,omitempty"`
	Alive          bool     `json:"alive,omitempty"`
	Exited         bool     `json:"exited,omitempty"`
	ExitCode       *int     `json:"exitCode,omitempty"`
}

func NewRequest(requestID string, operation Operation) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: operation}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported virtualizer protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("virtualizer request id is required")
	}
	switch request.Operation {
	case OperationDeploy, OperationRemove, OperationDiskCreate, OperationDiskDelete, OperationDiskInfo,
		OperationDiskResize, OperationSnapshotCreate, OperationSnapshotList, OperationSnapshotRestore,
		OperationMachineStart, OperationMachineStop, OperationMachineStatus:
		return nil
	default:
		return fmt.Errorf("unsupported virtualizer operation %q", request.Operation)
	}
}
