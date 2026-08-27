// Package toolchainobserver is the generic standalone Builder Package that
// accepts explicitly configured language runtimes, interpreters, and
// compilers. Shared protocol behavior lives in the public Builder Package SDK.
package toolchainobserver

import builderpackage "github.com/akive/xallet/backend/sdk/builderpackage"

const (
	DefaultPluginID      = builderpackage.DefaultPluginID
	DefaultPluginVersion = builderpackage.DefaultPluginVersion
)

type Candidate = builderpackage.Candidate
type ManifestConfig = builderpackage.ManifestConfig
type VersionRunner = builderpackage.VersionRunner
type ExecVersionRunner = builderpackage.ExecVersionRunner
type Config = builderpackage.Config
type Handler = builderpackage.Handler

func NewHandler(config Config) Handler {
	return builderpackage.NewHandler(config)
}
