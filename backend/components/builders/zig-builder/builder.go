// Package zigbuilder is the standalone Builder Package for Zig.
package zigbuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/zig-builder"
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
	config.Candidates = []builderprotocol.Candidate{{
		ID: "zig", Name: "Zig", Kind: "compiler",
		Commands: []string{"zig"}, VersionArgs: []string{"version"},
		Capabilities: []string{"build.zig"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("zig")}
	return toolchainobserver.NewHandler(config)
}
