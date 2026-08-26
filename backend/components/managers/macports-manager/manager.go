// Package macportsmanager is the standalone MacPorts Manager Package.
package macportsmanager

import (
	"strings"

	installerpackage "github.com/akive/xallet/backend/sdk/installerpackage"
)

const (
	DefaultPluginID      = "xallet.io/macports-manager"
	DefaultPluginVersion = "0.1.0"
)

type Config = installerpackage.Config
type Handler = installerpackage.Handler

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	config.Manager = "macports"
	return installerpackage.NewHandler(config)
}
