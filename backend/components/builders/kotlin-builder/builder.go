// Package kotlinbuilder is the standalone Builder Package for Kotlin.
package kotlinbuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/kotlin-builder"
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
		ID: "kotlinc", Name: "Kotlin", Kind: "toolchain",
		Commands: []string{"kotlinc"}, VersionArgs: []string{"-version"},
		Capabilities: []string{"build.kotlin", "runtime.kotlin"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("kotlin")}
	return toolchainobserver.NewHandler(config)
}
