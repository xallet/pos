// Package luabuilder is the standalone Builder Package for Lua.
package luabuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/lua-builder"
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
		ID: "lua", Name: "Lua", Kind: "interpreter",
		Commands: []string{"lua"}, VersionArgs: []string{"-v"},
		Capabilities: []string{"runtime.lua"},
	}}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("lua")}
	return toolchainobserver.NewHandler(config)
}
