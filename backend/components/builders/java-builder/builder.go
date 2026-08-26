// Package javabuilder is the standalone Builder Package for Java.
package javabuilder

import (
	"strings"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"
)

const (
	DefaultPluginID      = "xallet.io/java-builder"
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
	return builderpackage.NewHandler(config)
}
