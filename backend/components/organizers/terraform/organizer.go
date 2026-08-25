// Package terraform is the scoped Organizer Package definition for Terraform.
package terraform

import (
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/provideradapter"
)

const (
	DefaultPluginID = "xallet.io/terraform"
	DefaultVersion  = "0.1.0"
)

// NewHandler returns the command-backed Terraform Organizer handler.
func NewHandler() provideradapter.Handler {
	return provideradapter.NewHandler(provideradapter.Config{
		PluginID: DefaultPluginID,
		Version:  DefaultVersion,
		Provider: "terraform",
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceObservation,
			pluginprotocol.SurfaceAction,
			pluginprotocol.SurfaceReconciliation,
		},
		Capabilities: []string{
			string(pluginprotocol.CapabilityValidate),
			string(pluginprotocol.CapabilityPlan),
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
		},
		ValidateBinary: "terraform",
		ValidateArgs:   []string{"init", "-input=false", "-no-color"},
		PlanBinary:     "terraform",
		PlanArgs:       []string{"plan", "-input=false", "-no-color"},
		DeployBinary:   "terraform",
		DeployArgs:     []string{"apply", "-auto-approve", "-input=false", "-no-color"},
		ObserveBinary:  "terraform",
		ObserveArgs:    []string{"show", "-json"},
		ObserveResult:  provideradapter.TerraformObservation,
		RemoveBinary: func(string) string {
			return "terraform"
		},
		RemoveArgs: func(string) []string {
			return []string{"destroy", "-auto-approve", "-input=false", "-no-color"}
		},
	})
}
