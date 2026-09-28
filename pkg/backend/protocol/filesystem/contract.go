// Package filesystem defines the provider-neutral contract for a filesystem
// Organizer that reports bounded storage usage. Host paths remain private to
// the selected Package and never enter the public Computer graph.
package filesystem

import (
	"fmt"
	"strings"
	"time"
)

const Version = "xallet.filesystem.v1"

const (
	OperationUsage        = "usage"
	OperationEnsureVolume = "ensure-volume"
	OperationRemoveVolume = "remove-volume"
)

type Request struct {
	Protocol  string            `json:"protocol"`
	RequestID string            `json:"requestId"`
	Operation string            `json:"operation"`
	Path      string            `json:"path"`
	Labels    map[string]string `json:"labels,omitempty"`
}

type Response struct {
	Protocol   string    `json:"protocol"`
	RequestID  string    `json:"requestId"`
	OK         bool      `json:"ok"`
	Error      string    `json:"error,omitempty"`
	UsedBytes  int64     `json:"usedBytes,omitempty"`
	Available  bool      `json:"available,omitempty"`
	Status     string    `json:"status,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
}

func NewRequest(requestID, path string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: OperationUsage, Path: path}
}

func NewEnsureVolumeRequest(requestID, path string, labels map[string]string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: OperationEnsureVolume, Path: path, Labels: cloneLabels(labels)}
}

func NewRemoveVolumeRequest(requestID, path string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: OperationRemoveVolume, Path: path}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported filesystem protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("filesystem request id is required")
	}
	if request.Operation != OperationUsage && request.Operation != OperationEnsureVolume && request.Operation != OperationRemoveVolume {
		return fmt.Errorf("unsupported filesystem operation %q", request.Operation)
	}
	if strings.TrimSpace(request.Path) == "" {
		return fmt.Errorf("filesystem path is required")
	}
	return nil
}

func cloneLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(labels))
	for key, value := range labels {
		cloned[key] = value
	}
	return cloned
}
