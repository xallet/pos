// Package javabuilder is the standalone Builder Package for Java.
package javabuilder

import (
	"strings"

	toolchainobserver "github.com/akive/xallet/backend/components/builders/toolchain-observer"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
)

const (
	DefaultPluginID      = "xallet.io/java-builder"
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
			ID: "java", Name: "Java", Kind: "runtime",
			Commands: []string{"java"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"runtime.java"},
		},
		{
			ID: "javac", Name: "Java Compiler", Kind: "compiler",
			Commands: []string{"javac"}, VersionArgs: []string{"--version"},
			Capabilities: []string{"build.java"},
		},
	}
	config.Provides = []string{builderprotocol.ScopedObservationCapability("java")}
	return toolchainobserver.NewHandler(config)
}
