// Package rubybuilder is the standalone Builder Package for Ruby.
package rubybuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/ruby-builder"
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
		ID: "ruby", Name: "Ruby", Kind: "interpreter",
		Commands: []string{"ruby"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"runtime.ruby"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("ruby")}
	return builderpackage.NewHandler(config)
}
