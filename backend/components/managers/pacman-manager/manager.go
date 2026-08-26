// Package pacmanmanager is the standalone Pacman Manager Package.
package pacmanmanager

import (
	"strings"

	installermanager "github.com/akive/xallet/backend/components/managers/installer-manager"
)

const (
	DefaultPluginID      = "xallet.io/pacman-manager"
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
	config.Manager = "pacman"
	return installermanager.NewHandler(config)
}
