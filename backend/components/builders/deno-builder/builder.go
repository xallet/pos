// Package denobuilder is the standalone Builder Package for Deno.
package denobuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/deno-builder"
	DefaultPluginVersion = "0.1.0"
)

type Config = toolchainobserver.Config
type Handler = toolchainobserver.Handler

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
	return toolchainobserver.NewHandler(config)
}
