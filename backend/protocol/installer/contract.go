// Package installer defines the provider-neutral contract used by an
// installer Manager Package. Package names and manager IDs are intent; the
// selected Manager Package owns the native command mechanics.
package installer

import (
	"fmt"
	"strings"
)

const Version = "xallet.installer.v1"

// ScopedInstallActionCapabilityPrefix lets a Manager Package advertise
// ownership of one native package manager without claiming every installer
// action in the composition.
const ScopedInstallActionCapabilityPrefix = "package.install.action."

func ScopedInstallActionCapability(manager string) string {
	return ScopedInstallActionCapabilityPrefix + strings.ToLower(strings.TrimSpace(manager))
}

type Operation string

const (
	OperationVerify  Operation = "verify"
	OperationInstall Operation = "install"
	OperationRemove  Operation = "remove"
	OperationUpdate  Operation = "update"
	OperationList    Operation = "list"
	OperationCatalog Operation = "catalog"
)

type Request struct {
	Protocol   string    `json:"protocol"`
	RequestID  string    `json:"requestId"`
	Operation  Operation `json:"operation"`
	Manager    string    `json:"manager,omitempty"`
	Package    string    `json:"package"`
	Binary     string    `json:"binary,omitempty"`
	Capability string    `json:"capability,omitempty"`
	Command    string    `json:"command,omitempty"`
	Args       []string  `json:"args,omitempty"`
}

// BuilderRecipe is a provider-neutral installation hint returned by an
// Installer Manager Package for a requested Builder capability. Native
// command construction remains inside that Manager Package.
type BuilderRecipe struct {
	Capability string `json:"capability"`
	Manager    string `json:"manager"`
	Package    string `json:"package"`
	Binary     string `json:"binary"`
}

type Installation struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type Response struct {
	Protocol      string          `json:"protocol"`
	RequestID     string          `json:"requestId"`
	OK            bool            `json:"ok"`
	Error         string          `json:"error,omitempty"`
	Installed     bool            `json:"installed,omitempty"`
	Installations []Installation  `json:"installations,omitempty"`
	Recipes       []BuilderRecipe `json:"recipes,omitempty"`
}

func NewRequest(requestID string, operation Operation) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: operation}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported installer protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("installer request id is required")
	}
	switch request.Operation {
	case OperationCatalog:
		if strings.TrimSpace(request.Capability) == "" {
			return fmt.Errorf("installer catalog capability is required")
		}
		return nil
	case OperationVerify, OperationInstall, OperationRemove, OperationUpdate, OperationList:
		return nil
	default:
		return fmt.Errorf("unsupported installer operation %q", request.Operation)
	}
}
