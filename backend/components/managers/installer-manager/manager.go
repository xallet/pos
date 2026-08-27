// Package installermanager is the generic standalone Manager Package for
// provider-neutral installer actions. Shared protocol behavior lives in the
// public Installer Package SDK.
package installermanager

import installerpackage "github.com/akive/xallet/backend/sdk/installerpackage"

const (
	DefaultPluginID      = installerpackage.DefaultPluginID
	DefaultPluginVersion = installerpackage.DefaultPluginVersion
)

type CommandRunner = installerpackage.CommandRunner
type ExecCommandRunner = installerpackage.ExecCommandRunner
type Config = installerpackage.Config
type ManifestConfig = installerpackage.ManifestConfig
type Handler = installerpackage.Handler

func NewHandler(config Config) Handler {
	return installerpackage.NewHandler(config)
}
