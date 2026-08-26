// Package flatpakmanager is the standalone Flatpak Manager Package.
package flatpakmanager

import (
	"strings"

	installermanager "github.com/akive/xallet/backend/components/managers/installer-manager"
)

const (
	DefaultPluginID      = "xallet.io/flatpak-manager"
	DefaultPluginVersion = "0.1.0"
)

type Config = installermanager.Config
type Handler = installermanager.Handler

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	config.Manager = "flatpak"
	return installermanager.NewHandler(config)
}
