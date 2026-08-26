// Package gccbuilder is the standalone Builder Package for GCC.
package gccbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/gcc-builder"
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
		ID: "gcc", Name: "GCC", Kind: "compiler",
		Commands: []string{"gcc"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"build.c", "build.cpp"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("gcc")}
	return builderpackage.NewHandler(config)
}
