// Package clangbuilder is the standalone Builder Package for Clang.
package clangbuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/clang-builder"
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
	config.Candidates = []builderprotocol.Candidate{{
		ID: "clang", Name: "Clang", Kind: "compiler",
		Commands: []string{"clang"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"build.c", "build.cpp", "build.objective-c"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("clang")}
	return toolchainobserver.NewHandler(config)
}
