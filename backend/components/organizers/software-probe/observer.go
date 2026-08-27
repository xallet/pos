// Package softwareprobe is the reusable Package Observer Organizer driver.
package softwareprobe

import packageobserver "github.com/akive/xallet/backend/sdk/packageobserver"

const (
	DefaultPluginID      = packageobserver.DefaultPluginID
	DefaultPluginVersion = packageobserver.DefaultPluginVersion
)

type Candidate = packageobserver.Candidate
type PackageDefinition = packageobserver.PackageDefinition
type RelationshipDefinition = packageobserver.RelationshipDefinition
type ManifestConfig = packageobserver.ManifestConfig
type Config = packageobserver.Config
type Handler = packageobserver.Handler

func NewHandler(config Config) Handler {
	return packageobserver.NewHandler(config)
}
