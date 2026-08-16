package main

import (
	"os"

	"github.com/akive/xallet/backend/internal/adaptercomponent"
	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

func main() {
	handler := adaptercomponent.NewHandler(adaptercomponent.Config{
		PluginID: "xallet.io/vercel",
		Version:  "0.1.0",
		Provider: "vercel",
		// Vercel is an organizer for a Pocket's remote target. Virtualizer
		// remains temporarily advertised so existing cloud virtualizer Items
		// continue to reconcile during the migration.
		Kinds:                 []pluginprotocol.Kind{pluginprotocol.KindOrganizer, pluginprotocol.KindVirtualizer},
		Capabilities:          []string{string(pluginprotocol.CapabilityApply), string(pluginprotocol.CapabilityObserve), string(pluginprotocol.CapabilityRemove)},
		DeployBinary:          "npx",
		DeployArgs:            []string{"vercel", "deploy", "--yes"},
		RemoveBinary:          func(string) string { return "npx" },
		RemoveRequiresProject: true,
		RemoveArgs: func(project string) []string {
			return []string{"vercel", "remove", project, "--yes"}
		},
	})
	if err := pluginprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		os.Exit(1)
	}
}
