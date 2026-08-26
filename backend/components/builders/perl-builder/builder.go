// Package perlbuilder is the standalone Builder Package for Perl.
package perlbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/perl-builder"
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
		ID: "perl", Name: "Perl", Kind: "interpreter",
		Commands: []string{"perl"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"runtime.perl"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("perl")}
	return builderpackage.NewHandler(config)
}
