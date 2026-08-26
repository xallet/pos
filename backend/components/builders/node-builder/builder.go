// Package nodebuilder is the standalone Builder Package for Node.js.
package nodebuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/node-builder"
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
			ID: "node", Name: "Node.js", Kind: "interpreter",
			Commands: []string{"node"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.node"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("node")}
	return toolchainobserver.NewHandler(config)
}
