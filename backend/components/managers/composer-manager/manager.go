// Package composermanager is the standalone Composer Manager Package.
package composermanager

import (
	"strings"

	installerpackage "github.com/akive/xallet/backend/sdk/installerpackage"
)

const (
	DefaultPluginID      = "xallet.io/composer-manager"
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
	config.Manager = "composer"
	return installerpackage.NewHandler(config)
}
