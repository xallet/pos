// Package phpbuilder is the standalone Builder Package for PHP.
package phpbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/php-builder"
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
			ID: "php", Name: "PHP", Kind: "interpreter",
			Commands: []string{"php"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.php"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("php")}
	return builderpackage.NewHandler(config)
}
