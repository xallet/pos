// Package dotnetbuilder is the standalone Builder Package for .NET.
package dotnetbuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/dotnet-builder"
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
		ID: "dotnet", Name: ".NET", Kind: "runtime",
		Commands: []string{"dotnet"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"build.dotnet", "runtime.dotnet"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("dotnet")}
	return toolchainobserver.NewHandler(config)
}
