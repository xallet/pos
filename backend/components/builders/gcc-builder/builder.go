// Package gccbuilder is the standalone Builder Package for GCC.
package gccbuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/gcc-builder"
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
		ID: "gcc", Name: "GCC", Kind: "compiler",
		Commands: []string{"gcc"}, VersionArgs: []string{"--version"},
		Capabilities: []string{"build.c", "build.cpp"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("gcc")}
	return toolchainobserver.NewHandler(config)
}
