// Package vercel is the scoped Organizer Package definition for Vercel.
package vercel

import (
	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/provideradapter"
)

const (
	DefaultPluginID = "xallet.io/vercel"
	DefaultVersion  = "0.1.0"
)

// NewHandler returns the command-backed Vercel Organizer handler.
func NewHandler() provideradapter.Handler {
	return provideradapter.NewHandler(provideradapter.Config{
		PluginID: DefaultPluginID,
		Version:  DefaultVersion,
		Provider: "vercel",
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceObservation,
			pluginprotocol.SurfaceAction,
			pluginprotocol.SurfaceReconciliation,
		},
		SecretRefs:            []packageprotocol.SecretReference{{Name: "VERCEL_TOKEN", Capability: "action"}},
		Capabilities:          []string{string(pluginprotocol.CapabilityApply), string(pluginprotocol.CapabilityObserve), string(pluginprotocol.CapabilityRemove)},
		DeployBinary:          "npx",
		DeployArgs:            []string{"vercel", "deploy", "--yes"},
		RemoveBinary:          func(string) string { return "npx" },
		RemoveRequiresProject: true,
		RemoveArgs: func(project string) []string {
			return []string{"vercel", "remove", project, "--yes"}
		},
	})
}
