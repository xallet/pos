// Package bunbuilder is the standalone Builder Package for Bun.
package bunbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/bun-builder"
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
			ID: "bun", Name: "Bun", Kind: "runtime",
			Commands: []string{"bun"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.bun", "runtime.javascript"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("bun")}
	return builderpackage.NewHandler(config)
}
