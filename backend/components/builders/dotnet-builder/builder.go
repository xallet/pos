// Package dotnetbuilder is the standalone Builder Package for .NET.
package dotnetbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/dotnet-builder"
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
	config.Candidates = []builderprotocol.Candidate{{
		ID: "dotnet", Name: ".NET", Kind: "runtime",
		Commands: []string{"dotnet"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"build.dotnet", "runtime.dotnet"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("dotnet")}
	return builderpackage.NewHandler(config)
}
