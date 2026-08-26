// Package clangbuilder is the standalone Builder Package for Clang.
package clangbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/clang-builder"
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
		ID: "clang", Name: "Clang", Kind: "compiler",
		Commands: []string{"clang"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"build.c", "build.cpp", "build.objective-c"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("clang")}
	return builderpackage.NewHandler(config)
}
