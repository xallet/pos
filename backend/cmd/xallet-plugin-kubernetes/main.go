package main

import (
	"os"

	"github.com/akive/xallet/backend/internal/adaptercomponent"
	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

func main() {
	handler := adaptercomponent.NewHandler(adaptercomponent.Config{
		PluginID: "xallet.io/kubernetes",
		Version:  "0.1.0",
		Provider: "kubernetes",
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{
			string(pluginprotocol.CapabilityValidate),
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
		},
		// The Pocket organizer cwd is a Kubernetes manifest directory.
		// Credentials and cluster choice come from KUBECONFIG or the host's
		// standard kubectl configuration.
		ValidateBinary: "kubectl",
		ValidateArgs:   []string{"apply", "--dry-run=server", "-f", "."},
		DeployBinary:   "kubectl",
		DeployArgs:     []string{"apply", "-f", "."},
		ObserveBinary:  "kubectl",
		ObserveArgs:    []string{"get", "-f", ".", "-o", "json"},
		ObserveResult:  adaptercomponent.KubernetesObservation,
		RemoveBinary: func(string) string {
			return "kubectl"
		},
		RemoveArgs: func(string) []string {
			return []string{"delete", "-f", "."}
		},
	})
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		os.Exit(1)
	}
}
