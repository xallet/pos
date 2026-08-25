// Package cloudflare is the scoped Organizer Package definition for Cloudflare.
package cloudflare

import (
	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/provideradapter"
)

const (
	DefaultPluginID = "xallet.io/cloudflare"
	DefaultVersion  = "0.1.0"
)

// NewHandler returns the command-backed Cloudflare Organizer handler. Provider
// command selection belongs to this Package; cmd only starts its transport.
func NewHandler() provideradapter.Handler {
	return provideradapter.NewHandler(provideradapter.Config{
		PluginID: DefaultPluginID,
		Version:  DefaultVersion,
		Provider: "cloudflare",
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceObservation,
			pluginprotocol.SurfaceAction,
			pluginprotocol.SurfaceReconciliation,
		},
		SecretRefs:            []packageprotocol.SecretReference{{Name: "CLOUDFLARE_API_TOKEN", Capability: "action"}},
		Capabilities:          []string{string(pluginprotocol.CapabilityApply), string(pluginprotocol.CapabilityObserve), string(pluginprotocol.CapabilityRemove)},
		DeployBinary:          "npx",
		DeployArgs:            []string{"wrangler", "deploy"},
		RemoveBinary:          func(string) string { return "npx" },
		RemoveRequiresProject: true,
		RemoveArgs: func(project string) []string {
			return []string{"wrangler", "delete", "--name", project, "--force"}
		},
	})
}
