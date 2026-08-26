// Package rustbuilder is the standalone Builder Package for Rust.
package rustbuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/rust-builder"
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
			ID: "rust", Name: "Rust", Kind: "toolchain",
			Commands: []string{"rustc"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.rust", "build.rust"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("rust")}
	return toolchainobserver.NewHandler(config)
}
