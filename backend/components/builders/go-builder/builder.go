// Package gobuilder is the standalone Builder Package for Go.
package gobuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/go-builder"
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
			ID: "go", Name: "Go", Kind: "toolchain",
			Commands: []string{"go"}, VersionArgs: []string{"version"},
			Capabilities: []string{"runtime.go", "build.go"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("go")}
	return toolchainobserver.NewHandler(config)
}
