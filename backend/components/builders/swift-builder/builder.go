// Package swiftbuilder is the standalone Builder Package for Swift.
package swiftbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/swift-builder"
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
		ID: "swift", Name: "Swift", Kind: "toolchain",
		Commands: []string{"swift"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"build.swift", "runtime.swift"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("swift")}
	return builderpackage.NewHandler(config)
}
