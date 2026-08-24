package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RuntimeProtocol identifies the local xalletd runtime contract. Clients use
// this value to distinguish a compatible Xallet daemon from an unrelated
// process listening on the configured HTTP port.
const RuntimeProtocol = "xallet.runtime/v1"

// RuntimeVersion is the version of the local daemon contract. It is separate
// from the public API version because desktop and CLI clients first need to
// know whether they have found the right local runtime at all.
const RuntimeVersion = "0.1.0"

// RuntimeDescriptor is a small, local-only description of the daemon that
// currently owns a user's Xallet runtime. It contains no credentials or
// identity private material.
type RuntimeDescriptor struct {
	Schema    string    `json:"schema"`
	Protocol  string    `json:"protocol"`
	Version   string    `json:"version"`
	Service   string    `json:"service"`
	PID       int       `json:"pid"`
	Bind      string    `json:"bind"`
	HTTPURL   string    `json:"httpUrl"`
	NodeID    string    `json:"nodeId,omitempty"`
	StatePath string    `json:"statePath,omitempty"`
	StartedAt time.Time `json:"startedAt"`
}

// RuntimeDescriptorPath returns the stable per-user descriptor location.
func RuntimeDescriptorPath(root string) string {
	return filepath.Join(root, ".xallet", "runtime.json")
}

// RuntimeLockPath returns the stable per-user lock location.
func RuntimeLockPath(root string) string {
	return filepath.Join(root, ".xallet", "runtime.lock")
}

// RuntimeLease keeps the local daemon lease held for the life of xalletd.
// The OS-level file lock prevents two daemons using the same runtime root from
// opening the same control plane concurrently.
type RuntimeLease struct {
	file           *os.File
	root           string
	descriptorPath string
	descriptor     RuntimeDescriptor
}

// AcquireRuntimeLease claims the per-user runtime root and publishes its
// descriptor before xalletd opens the durable control plane.
func AcquireRuntimeLease(root, bind, statePath string) (*RuntimeLease, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("xallet runtime root is required")
	}
	directory := filepath.Join(root, ".xallet")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, fmt.Errorf("create xallet runtime directory: %w", err)
	}
	lockPath := RuntimeLockPath(root)
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open xallet runtime lock: %w", err)
	}
	if err := lockRuntimeFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("xallet runtime already owns %s: %w", root, err)
	}

	descriptor := RuntimeDescriptor{
		Schema:    "xallet.runtime/v1",
		Protocol:  RuntimeProtocol,
		Version:   RuntimeVersion,
		Service:   "xalletd",
		PID:       os.Getpid(),
		Bind:      bind,
		HTTPURL:   runtimeHTTPURL(bind),
		StatePath: statePath,
		StartedAt: time.Now().UTC(),
	}
	lease := &RuntimeLease{
		file:           file,
		root:           root,
		descriptorPath: RuntimeDescriptorPath(root),
		descriptor:     descriptor,
	}
	if err := lease.writeDescriptor(); err != nil {
		_ = unlockRuntimeFile(file)
		_ = file.Close()
		return nil, err
	}
	return lease, nil
}

// SetNodeID adds the local public node identifier after the durable store has
// loaded it. The descriptor remains safe to expose to local clients.
func (l *RuntimeLease) SetNodeID(nodeID string) error {
	if l == nil {
		return errors.New("nil xallet runtime lease")
	}
	l.descriptor.NodeID = strings.TrimSpace(nodeID)
	return l.writeDescriptor()
}

// Descriptor returns the current local runtime descriptor.
func (l *RuntimeLease) Descriptor() RuntimeDescriptor {
	if l == nil {
		return RuntimeDescriptor{}
	}
	return l.descriptor
}

// Close removes the descriptor and releases the OS lease.
func (l *RuntimeLease) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	var firstErr error
	if err := os.Remove(l.descriptorPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		firstErr = err
	}
	if err := unlockRuntimeFile(l.file); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := l.file.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	l.file = nil
	return firstErr
}

func (l *RuntimeLease) writeDescriptor() error {
	payload, err := json.MarshalIndent(l.descriptor, "", "  ")
	if err != nil {
		return fmt.Errorf("encode xallet runtime descriptor: %w", err)
	}
	temporary := fmt.Sprintf("%s.%d.tmp", l.descriptorPath, os.Getpid())
	if err := os.WriteFile(temporary, append(payload, '\n'), 0o600); err != nil {
		return fmt.Errorf("write xallet runtime descriptor: %w", err)
	}
	if err := os.Rename(temporary, l.descriptorPath); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("publish xallet runtime descriptor: %w", err)
	}
	return nil
}

func runtimeHTTPURL(bind string) string {
	if strings.HasPrefix(bind, "http://") || strings.HasPrefix(bind, "https://") {
		return bind
	}
	host, port, err := net.SplitHostPort(bind)
	if err != nil {
		return "http://" + bind
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
