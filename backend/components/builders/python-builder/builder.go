// Package pythonbuilder is the standalone Builder Package for Python.
package pythonbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/python-builder"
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
			ID: "python", Name: "Python", Kind: "interpreter",
			Commands: []string{"python3", "python"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.python"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("python")}
	return builderpackage.NewHandler(config)
}
