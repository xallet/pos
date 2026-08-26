// Package zigbuilder is the standalone Builder Package for Zig.
package zigbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/zig-builder"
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
		ID: "zig", Name: "Zig", Kind: "compiler",
		Commands: []string{"zig"}, VersionArgs: []string{"version"},
		Capabilities: []string{"build.zig"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("zig")}
	return builderpackage.NewHandler(config)
}
