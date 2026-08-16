package main

import (
	"os"

	"github.com/akive/xallet/backend/internal/adaptercomponent"
	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

func main() {
	handler := adaptercomponent.NewHandler(adaptercomponent.Config{
		PluginID: "xallet.io/terraform",
		Version:  "0.1.0",
		Provider: "terraform",
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{
			string(pluginprotocol.CapabilityValidate),
			string(pluginprotocol.CapabilityPlan),
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
		},
		ValidateBinary: "terraform",
		// Terraform initialization is the prerequisite for provider validation
		// and planning. It is idempotent, so it can safely be the organizer's
		// validate phase.
		ValidateArgs:  []string{"init", "-input=false", "-no-color"},
		PlanBinary:    "terraform",
		PlanArgs:      []string{"plan", "-input=false", "-no-color"},
		DeployBinary:  "terraform",
		DeployArgs:    []string{"apply", "-auto-approve", "-input=false", "-no-color"},
		ObserveBinary: "terraform",
		ObserveArgs:   []string{"show", "-json"},
		ObserveResult: adaptercomponent.TerraformObservation,
		RemoveBinary: func(string) string {
			return "terraform"
		},
		RemoveArgs: func(string) []string {
			return []string{"destroy", "-auto-approve", "-input=false", "-no-color"}
		},
	})
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		os.Exit(1)
	}
}
