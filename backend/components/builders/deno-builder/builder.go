// Package denobuilder is the standalone Builder Package for Deno.
package denobuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/deno-builder"
	DefaultPluginVersion = "0.1.0"
)

type Config = builderpackage.Config
type Handler = builderpackage.Handler

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	config.Candidates = []builderprotocol.Candidate{
		{
			ID: "deno", Name: "Deno", Kind: "runtime",
			Commands: []string{"deno"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.deno", "runtime.javascript"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("deno")}
	return builderpackage.NewHandler(config)
}
