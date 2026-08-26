// Package nodebuilder is the standalone Builder Package for Node.js.
package nodebuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/node-builder"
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
			ID: "node", Name: "Node.js", Kind: "interpreter",
			Commands: []string{"node"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.node"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("node")}
	return builderpackage.NewHandler(config)
}
