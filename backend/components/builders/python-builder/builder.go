// Package pythonbuilder is the standalone Builder Package for Python.
package pythonbuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/python-builder"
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
			ID: "python", Name: "Python", Kind: "interpreter",
			Commands: []string{"python3", "python"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.python"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("python")}
	return toolchainobserver.NewHandler(config)
}
