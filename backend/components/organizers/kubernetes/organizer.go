// Package kubernetes is the scoped Organizer Package definition for Kubernetes.
package kubernetes

import (
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/provideradapter"
)

const (
	DefaultPluginID = "xallet.io/kubernetes"
	DefaultVersion  = "0.1.0"
)

// NewHandler returns the command-backed Kubernetes Organizer handler.
func NewHandler() provideradapter.Handler {
	return provideradapter.NewHandler(provideradapter.Config{
		PluginID: DefaultPluginID,
		Version:  DefaultVersion,
		Provider: "kubernetes",
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceObservation,
			pluginprotocol.SurfaceAction,
			pluginprotocol.SurfaceReconciliation,
		},
		Capabilities: []string{
			string(pluginprotocol.CapabilityValidate),
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
		},
		ValidateBinary: "kubectl",
		ValidateArgs:   []string{"apply", "--dry-run=server", "-f", "."},
		DeployBinary:   "kubectl",
		DeployArgs:     []string{"apply", "-f", "."},
		ObserveBinary:  "kubectl",
		ObserveArgs:    []string{"get", "-f", ".", "-o", "json"},
		ObserveResult:  provideradapter.KubernetesObservation,
		RemoveBinary: func(string) string {
			return "kubectl"
		},
		RemoveArgs: func(string) []string {
			return []string{"delete", "-f", "."}
		},
	})
}
