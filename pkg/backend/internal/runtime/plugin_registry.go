package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	packagekernel "github.com/xallet/xallet/kernel"
	packageprotocol "github.com/xallet/xallet/protocol"
	"github.com/xallet/xallet/protocol/plugin"
	"gopkg.in/yaml.v3"
)

type PluginReference struct {
	Source     string `json:"source"`
	Version    string `json:"version,omitempty"`
	Capability string `json:"capability,omitempty"`
}

type PluginArtifact struct {
	OS         string `json:"os,omitempty"`
	Arch       string `json:"arch,omitempty"`
	URL        string `json:"url,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	Executable string `json:"executable,omitempty"`
}

type PackageTrust = packagekernel.PackageTrustLevel

const (
	PackageTrustLocal     = packagekernel.PackageTrustLocal
	PackageTrustTrusted   = packagekernel.PackageTrustTrusted
	PackageTrustUntrusted = packagekernel.PackageTrustUntrusted
)

type PluginManifest struct {
	ID                string                                `json:"id"`
	Name              string                                `json:"name,omitempty"`
	Version           string                                `json:"version"`
	Publisher         string                                `json:"publisher,omitempty"`
	Protocol          string                                `json:"protocol"`
	Provider          string                                `json:"provider,omitempty"`
	Roles             []PackageRole                         `json:"roles"`
	Kinds             []pluginprotocol.Kind                 `json:"kinds"`
	Surfaces          []pluginprotocol.Surface              `json:"surfaces,omitempty" yaml:"surfaces,omitempty"`
	Capabilities      []string                              `json:"capabilities"`
	Provides          []string                              `json:"provides,omitempty"`
	Requires          []PackageRequirement                  `json:"requires,omitempty"`
	Conflicts         []PackageRequirement                  `json:"conflicts,omitempty"`
	Trust             PackageTrust                          `json:"trust,omitempty"`
	Signature         *PluginManifestSignature              `json:"signature,omitempty"`
	SignatureVerified bool                                  `json:"-" yaml:"-"`
	Relationships     []packageprotocol.PackageRelationship `json:"relationships,omitempty" yaml:"relationships,omitempty"`
	SecretRefs        []packageprotocol.SecretReference     `json:"secretRefs,omitempty" yaml:"secretRefs,omitempty"`
	Platforms         []string                              `json:"platforms,omitempty"`
	// Driver identifies the reusable implementation that hosts this Package
	// definition. It is deliberately separate from the Package ID: many
	// declarative Packages may share one driver process.
	Driver string `json:"driver,omitempty" yaml:"driver,omitempty"`
	// Config is Package-owned declarative configuration consumed by its Driver.
	// It is signed with the manifest and passed to the external process only as
	// startup configuration; secrets must use SecretRefs instead.
	Config      json.RawMessage  `json:"config,omitempty" yaml:"config,omitempty"`
	Executable  string           `json:"executable,omitempty"`
	Transport   string           `json:"transport,omitempty"`
	Artifacts   []PluginArtifact `json:"artifacts,omitempty"`
	Permissions []string         `json:"permissions,omitempty"`
}

func (manifest PluginManifest) EffectiveTrust() PackageTrust {
	trust := PackageTrust(strings.ToLower(strings.TrimSpace(string(manifest.Trust))))
	if trust == "" {
		return PackageTrustLocal
	}
	return trust
}

// EffectiveRoles lets older development manifests that only declared plugin
// kinds still participate in the Package graph. New manifests should declare
// roles explicitly; kinds describe the plugin operation surface.
func (manifest PluginManifest) EffectiveRoles() []PackageRole {
	if len(manifest.Roles) > 0 {
		return append([]PackageRole(nil), manifest.Roles...)
	}
	roles := make([]PackageRole, 0, len(manifest.Kinds))
	for _, kind := range manifest.Kinds {
		var role PackageRole
		switch kind {
		case pluginprotocol.KindOrganizer, pluginprotocol.KindVirtualizer:
			role = PackageRoleOrganizer
		case pluginprotocol.KindManager, pluginprotocol.KindContainer:
			role = PackageRoleManager
		case pluginprotocol.KindWorker:
			role = PackageRoleWorker
		case pluginprotocol.KindPackage:
			role = PackageRoleBuilder
		}
		if role != "" && !packageRolePresent(roles, role) {
			roles = append(roles, role)
		}
	}
	return roles
}

func packageRolePresent(values []PackageRole, wanted PackageRole) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

type PluginRegistrySource interface {
	LoadPlugins(context.Context) ([]PluginManifest, error)
}

func (s FilesystemRegistrySource) LoadPlugins(_ context.Context) ([]PluginManifest, error) {
	return loadPluginEntriesFromFilesystem(s.Root)
}

func (s BundleRegistrySource) LoadPlugins(_ context.Context) ([]PluginManifest, error) {
	if len(s.Plugins) > 0 {
		return append([]PluginManifest(nil), s.Plugins...), nil
	}
	if strings.TrimSpace(s.Path) == "" {
		return []PluginManifest{}, nil
	}
	payload, err := os.ReadFile(s.Path)
	if err != nil {
		return nil, fmt.Errorf("read registry bundle %s: %w", s.Path, err)
	}
	bundle, err := parseRegistryBundle(payload, s.Path)
	if err != nil {
		return nil, err
	}
	return bundle.Plugins, nil
}

func (s RemoteRegistrySource) LoadPlugins(ctx context.Context) ([]PluginManifest, error) {
	if strings.TrimSpace(s.URL) == "" {
		return []PluginManifest{}, nil
	}
	client := s.Client
	if client == nil {
		client = defaultRegistryHTTPClient()
	}
	payload, err := fetchRegistryPayload(ctx, client, s.URL)
	if err != nil {
		return nil, err
	}
	bundle, err := parseRegistryBundle(payload, s.URL)
	if err != nil {
		return nil, err
	}
	return bundle.Plugins, nil
}

func loadPluginEntriesFromFilesystem(root string) ([]PluginManifest, error) {
	matches := []string{}
	for _, pattern := range []string{"*.xallet.yaml", "*.xallet.yml"} {
		found, err := filepath.Glob(filepath.Join(root, "infra", "registry", "plugins", pattern))
		if err != nil {
			return nil, err
		}
		matches = append(matches, found...)
	}
	sort.Strings(matches)
	entries := make([]PluginManifest, 0, len(matches))
	for _, path := range matches {
		payload, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		entry, err := parsePluginManifest(payload, path)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func parsePluginManifest(payload []byte, source string) (PluginManifest, error) {
	var document any
	if err := yaml.Unmarshal(payload, &document); err != nil {
		return PluginManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return PluginManifest{}, fmt.Errorf("%s: normalize YAML: %w", source, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.DisallowUnknownFields()
	var manifest PluginManifest
	if err := decoder.Decode(&manifest); err != nil {
		return PluginManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	if err := validatePluginManifest(manifest); err != nil {
		return PluginManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	return manifest, nil
}

func validatePluginManifest(manifest PluginManifest) error {
	if strings.TrimSpace(manifest.ID) == "" || strings.TrimSpace(manifest.Version) == "" {
		return fmt.Errorf("plugin requires id and version")
	}
	if manifest.Protocol != pluginprotocol.Version {
		return fmt.Errorf("plugin %s uses unsupported protocol %q", manifest.ID, manifest.Protocol)
	}
	if len(manifest.Kinds) == 0 {
		return fmt.Errorf("plugin %s requires at least one kind", manifest.ID)
	}
	if len(manifest.Capabilities) == 0 {
		return fmt.Errorf("plugin %s requires at least one capability", manifest.ID)
	}
	if pluginprotocol.ConfigPresent(manifest.Config) {
		if strings.TrimSpace(manifest.Driver) == "" {
			return fmt.Errorf("plugin %s declares config without a driver", manifest.ID)
		}
		if err := pluginprotocol.ValidateConfig(manifest.Config); err != nil {
			return fmt.Errorf("plugin %s: %w", manifest.ID, err)
		}
	}
	for _, role := range manifest.Roles {
		switch role {
		case PackageRoleOrganizer, PackageRoleManager, PackageRoleBuilder, PackageRoleWorker:
		default:
			return fmt.Errorf("plugin %s has unsupported Package role %q", manifest.ID, role)
		}
	}
	seenSurfaces := make(map[pluginprotocol.Surface]struct{}, len(manifest.Surfaces))
	for _, surface := range manifest.Surfaces {
		if err := pluginprotocol.ValidateSurface(surface); err != nil {
			return fmt.Errorf("plugin %s: %w", manifest.ID, err)
		}
		if _, exists := seenSurfaces[surface]; exists {
			return fmt.Errorf("plugin %s declares surface %q more than once", manifest.ID, surface)
		}
		seenSurfaces[surface] = struct{}{}
	}
	for _, requirement := range manifest.Requires {
		if strings.TrimSpace(requirement.PackageID) == "" && strings.TrimSpace(requirement.Capability) == "" && requirement.Role == "" {
			return fmt.Errorf("plugin %s has an empty Package requirement", manifest.ID)
		}
	}
	for _, conflict := range manifest.Conflicts {
		if strings.TrimSpace(conflict.PackageID) == "" && strings.TrimSpace(conflict.Capability) == "" && conflict.Role == "" {
			return fmt.Errorf("plugin %s has an empty Package conflict", manifest.ID)
		}
	}
	switch manifest.EffectiveTrust() {
	case PackageTrustLocal, PackageTrustTrusted, PackageTrustUntrusted:
	default:
		return fmt.Errorf("plugin %s has unsupported trust level %q", manifest.ID, manifest.Trust)
	}
	if err := packageprotocol.ValidateSecretReferences(manifest.SecretRefs); err != nil {
		return fmt.Errorf("plugin %s: %w", manifest.ID, err)
	}
	for _, artifact := range manifest.Artifacts {
		if err := validatePluginChecksum(artifact.SHA256); err != nil {
			return fmt.Errorf("plugin %s artifact: %w", manifest.ID, err)
		}
	}
	if err := validatePluginManifestSignature(manifest); err != nil {
		return fmt.Errorf("plugin %s: %w", manifest.ID, err)
	}
	seenRelationships := make(map[string]struct{}, len(manifest.Relationships))
	for _, relationship := range manifest.Relationships {
		if err := relationship.Validate(); err != nil {
			return fmt.Errorf("plugin %s: %w", manifest.ID, err)
		}
		key := string(relationship.Kind) + "\x00" + strings.TrimSpace(relationship.Target)
		if _, exists := seenRelationships[key]; exists {
			return fmt.Errorf("plugin %s declares Package relationship %q to %q more than once", manifest.ID, relationship.Kind, relationship.Target)
		}
		seenRelationships[key] = struct{}{}
	}
	return nil
}

func (c Catalog) PluginEntries() []PluginManifest {
	return append([]PluginManifest(nil), c.pluginEntries...)
}

func (c Catalog) ResolvePlugin(reference PluginReference, kind PocketItemKind) (PluginManifest, error) {
	return c.resolvePluginKind(reference, pluginprotocol.Kind(kind))
}

// ResolveOrganizer resolves a control-plane plugin independently from an Item
// kind. Organizers reconcile a Pocket and are not materialized as Loads.
func (c Catalog) ResolveOrganizer(reference PluginReference) (PluginManifest, error) {
	return c.resolvePluginKind(reference, pluginprotocol.KindOrganizer)
}

func (c Catalog) resolvePluginKind(reference PluginReference, kind pluginprotocol.Kind) (PluginManifest, error) {
	source := strings.TrimSpace(reference.Source)
	if source == "" {
		return PluginManifest{}, fmt.Errorf("plugin source is required")
	}
	candidates := make([]PluginManifest, 0)
	for _, entry := range c.pluginEntries {
		if entry.ID != source || !pluginSupportsKind(entry, kind) || !pluginVersionSatisfies(entry.Version, reference.Version) {
			continue
		}
		candidates = append(candidates, entry)
	}
	if len(candidates) == 0 {
		return PluginManifest{}, fmt.Errorf("plugin %s version %q is unavailable for kind %s", source, reference.Version, kind)
	}
	sort.Slice(candidates, func(i, j int) bool { return comparePluginVersions(candidates[i].Version, candidates[j].Version) > 0 })
	return candidates[0], nil
}

func pluginSupportsKind(manifest PluginManifest, kind pluginprotocol.Kind) bool {
	for _, supported := range manifest.Kinds {
		if string(supported) == string(kind) {
			return true
		}
	}
	return false
}

func pluginVersionSatisfies(version, constraint string) bool {
	constraint = strings.TrimSpace(constraint)
	if constraint == "" || constraint == "*" {
		return true
	}
	if strings.HasPrefix(constraint, "^") {
		want := strings.TrimPrefix(constraint, "^")
		versionParts := pluginVersionParts(version)
		wantParts := pluginVersionParts(want)
		if versionParts[0] != wantParts[0] || comparePluginVersions(version, want) < 0 {
			return false
		}
		if wantParts[0] == 0 && versionParts[1] != wantParts[1] {
			return false
		}
		if wantParts[0] == 0 && wantParts[1] == 0 && versionParts[2] != wantParts[2] {
			return false
		}
		return true
	}
	if strings.HasPrefix(constraint, "~") {
		want := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(constraint, "~>"), "~"))
		return majorPluginVersion(version) == majorPluginVersion(want) && minorPluginVersion(version) == minorPluginVersion(want) && comparePluginVersions(version, want) >= 0
	}
	return version == constraint
}

func comparePluginVersions(left, right string) int {
	leftParts := pluginVersionParts(left)
	rightParts := pluginVersionParts(right)
	for index := 0; index < 3; index++ {
		if leftParts[index] > rightParts[index] {
			return 1
		}
		if leftParts[index] < rightParts[index] {
			return -1
		}
	}
	return 0
}

func pluginVersionParts(version string) [3]int {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	parts := strings.Split(version, ".")
	result := [3]int{}
	for index := 0; index < len(parts) && index < 3; index++ {
		digits := strings.FieldsFunc(parts[index], func(r rune) bool { return r < '0' || r > '9' })
		if len(digits) > 0 {
			result[index], _ = strconv.Atoi(digits[0])
		}
	}
	return result
}

func majorPluginVersion(version string) int { return pluginVersionParts(version)[0] }
func minorPluginVersion(version string) int { return pluginVersionParts(version)[1] }

func pluginExecutable(manifest PluginManifest, root string) string {
	return pluginExecutableForPlatform(manifest, root, runtime.GOOS, runtime.GOARCH)
}

func pluginExecutableForPlatform(manifest PluginManifest, root, goos, goarch string) string {
	path := strings.TrimSpace(manifest.Executable)
	if path == "" {
		for _, artifact := range manifest.Artifacts {
			if artifact.OS == goos && artifact.Arch == goarch && artifact.Executable != "" {
				path = artifact.Executable
				break
			}
		}
	}
	// Registry driver names are portable, but Windows builds emit .exe. Do
	// not depend on PATH/PATHEXT lookup: checksum verification and execution
	// must refer to the same explicit local artifact.
	if path != "" && goos == "windows" && filepath.Ext(strings.ReplaceAll(path, `\`, "/")) == "" {
		path += ".exe"
	}
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func installPlugin(ctx context.Context, root string, manifest PluginManifest) (string, error) {
	cachePath, err := pluginCachePath(root, manifest)
	if err != nil {
		return "", err
	}
	local := pluginExecutable(manifest, root)
	artifact, hasArtifact := pluginArtifactForHost(manifest)
	if strings.TrimSpace(local) != "" {
		if info, err := os.Stat(local); err == nil && !info.IsDir() {
			if hasArtifact {
				if err := verifyPluginChecksum(local, artifact.SHA256); err != nil {
					return "", fmt.Errorf("verify local plugin %s: %w", manifest.ID, err)
				}
			}
			return local, nil
		}
	}
	if !hasArtifact || strings.TrimSpace(artifact.URL) == "" {
		return "", nil
	}
	if info, err := os.Stat(cachePath); err == nil && !info.IsDir() {
		if err := verifyPluginChecksum(cachePath, artifact.SHA256); err == nil {
			return cachePath, nil
		}
	}
	payload, err := fetchRegistryPayload(ctx, defaultRegistryHTTPClient(), artifact.URL)
	if err != nil {
		return "", fmt.Errorf("download plugin %s: %w", manifest.ID, err)
	}
	if err := verifyPluginBytes(payload, artifact.SHA256); err != nil {
		return "", fmt.Errorf("verify plugin %s: %w", manifest.ID, err)
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return "", fmt.Errorf("create plugin cache: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(cachePath), ".plugin-*")
	if err != nil {
		return "", fmt.Errorf("create plugin cache file: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if _, err := temporary.Write(payload); err != nil {
		temporary.Close()
		return "", fmt.Errorf("write plugin cache: %w", err)
	}
	if err := temporary.Chmod(0o755); err != nil {
		temporary.Close()
		return "", fmt.Errorf("set plugin permissions: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close plugin cache: %w", err)
	}
	if err := os.Rename(temporaryName, cachePath); err != nil {
		return "", fmt.Errorf("install plugin: %w", err)
	}
	return cachePath, nil
}

func pluginArtifactForHost(manifest PluginManifest) (PluginArtifact, bool) {
	for _, artifact := range manifest.Artifacts {
		if artifact.OS == runtime.GOOS && artifact.Arch == runtime.GOARCH {
			return artifact, true
		}
	}
	return PluginArtifact{}, false
}

func verifyPluginChecksum(path, expected string) error {
	payload, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return verifyPluginBytes(payload, expected)
}

func verifyPluginBytes(payload []byte, expected string) error {
	expected = strings.TrimSpace(strings.ToLower(expected))
	if expected == "" {
		return nil
	}
	if err := validatePluginChecksum(expected); err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	if fmt.Sprintf("%x", digest) != expected {
		return fmt.Errorf("sha256 mismatch")
	}
	return nil
}

func validatePluginChecksum(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if len(value) != sha256.Size*2 {
		return fmt.Errorf("sha256 must contain %d hexadecimal characters", sha256.Size*2)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return fmt.Errorf("sha256 must be hexadecimal")
	}
	return nil
}

func pluginCachePath(root string, manifest PluginManifest) (string, error) {
	if strings.TrimSpace(manifest.ID) == "" || strings.TrimSpace(manifest.Version) == "" {
		return "", fmt.Errorf("plugin cache requires id and version")
	}
	// Registry identities are data, never filesystem path components. Hash
	// versions too: remote registries may use tags rather than semantic versions.
	id := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(manifest.ID))))
	artifact, _ := pluginArtifactForHost(manifest)
	identity, err := json.Marshal(struct {
		Version string
		URL     string
		SHA256  string
	}{strings.TrimSpace(manifest.Version), strings.TrimSpace(artifact.URL), strings.ToLower(strings.TrimSpace(artifact.SHA256))})
	if err != nil {
		return "", err
	}
	version := sha256.Sum256(identity)
	return filepath.Join(root, ".xallet", "plugins", fmt.Sprintf("%x", id), fmt.Sprintf("%x", version), runtime.GOOS+"-"+runtime.GOARCH, "plugin"), nil
}

func defaultRegistryHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

func fetchRegistryPayload(ctx context.Context, client *http.Client, source string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, fmt.Errorf("create registry request: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("fetch registry bundle: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("fetch registry bundle: HTTP %s", response.Status)
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("read registry bundle: %w", err)
	}
	return payload, nil
}
