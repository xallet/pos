// Package drive defines the provider-neutral contract for a drive-mount
// Organizer Package. The kernel sends a named secret reference, never the
// referenced credential value; the Organizer owns rclone/FUSE mechanics.
package drive

import (
	"fmt"
	"strings"
)

const Version = "xallet.drive.v1"

const (
	OperationMount   = "mount"
	OperationUnmount = "unmount"
	OperationHealth  = "health"
)

type Request struct {
	Protocol   string `json:"protocol"`
	RequestID  string `json:"requestId"`
	Operation  string `json:"operation"`
	DiskID     string `json:"diskId"`
	DriveID    string `json:"driveId"`
	Provider   string `json:"provider"`
	RootFolder string `json:"rootFolder,omitempty"`
	MountPoint string `json:"mountPoint"`
	SecretRef  string `json:"secretRef,omitempty"`
}

type Response struct {
	Protocol   string `json:"protocol"`
	RequestID  string `json:"requestId"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	Status     string `json:"status,omitempty"`
	Adapter    string `json:"adapter,omitempty"`
	Remote     string `json:"remote,omitempty"`
	MountPoint string `json:"mountPoint,omitempty"`
	PID        int    `json:"pid,omitempty"`
	Identity   string `json:"identity,omitempty"`
}

func NewMountRequest(requestID string, diskID string, driveID string, provider string, rootFolder string, mountPoint string, secretRef string) Request {
	return Request{
		Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: OperationMount,
		DiskID: strings.TrimSpace(diskID), DriveID: strings.TrimSpace(driveID),
		Provider: strings.TrimSpace(provider), RootFolder: strings.TrimSpace(rootFolder),
		MountPoint: strings.TrimSpace(mountPoint), SecretRef: strings.TrimSpace(secretRef),
	}
}

func NewUnmountRequest(requestID string, diskID string, driveID string, provider string, rootFolder string, mountPoint string, secretRef string) Request {
	request := NewMountRequest(requestID, diskID, driveID, provider, rootFolder, mountPoint, secretRef)
	request.Operation = OperationUnmount
	return request
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported drive protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("drive request id is required")
	}
	if request.Operation != OperationMount && request.Operation != OperationUnmount && request.Operation != OperationHealth {
		return fmt.Errorf("unsupported drive operation %q", request.Operation)
	}
	if request.Operation == OperationHealth {
		return nil
	}
	if strings.TrimSpace(request.DiskID) == "" || strings.TrimSpace(request.DriveID) == "" {
		return fmt.Errorf("drive and disk ids are required")
	}
	if strings.TrimSpace(request.MountPoint) == "" {
		return fmt.Errorf("drive mount point is required")
	}
	if request.Operation == OperationMount && strings.TrimSpace(request.Provider) == "" {
		return fmt.Errorf("drive provider is required")
	}
	return nil
}
