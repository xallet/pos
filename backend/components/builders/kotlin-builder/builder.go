// Package kotlinbuilder is the standalone Builder Package for Kotlin.
package kotlinbuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/kotlin-builder"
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
		ID: "kotlinc", Name: "Kotlin", Kind: "toolchain",
		Commands: []string{"kotlinc"}, VersionArgs: []string{"-version"},
		Capabilities: []string{"build.kotlin", "runtime.kotlin"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("kotlin")}
	return builderpackage.NewHandler(config)
}
