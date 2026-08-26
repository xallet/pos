// Package pnpmmanager is the standalone pnpm Manager Package.
package pnpmmanager

import (
	"strings"

	installermanager "github.com/akive/xallet/backend/components/managers/installer-manager"
)

const (
	DefaultPluginID      = "xallet.io/pnpm-manager"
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
	config.Manager = "pnpm"
	return installermanager.NewHandler(config)
}
