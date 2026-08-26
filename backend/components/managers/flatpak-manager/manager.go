// Package flatpakmanager is the standalone Flatpak Manager Package.
package flatpakmanager

import (
	"strings"

	installerpackage "github.com/akive/xallet/backend/sdk/installerpackage"
)

const (
	DefaultPluginID      = "xallet.io/flatpak-manager"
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
	config.Manager = "flatpak"
	return installerpackage.NewHandler(config)
}
