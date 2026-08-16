package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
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

	"github.com/akive/xallet/backend/internal/pluginprotocol"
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

type PluginManifest struct {
	ID           string                `json:"id"`
	Name         string                `json:"name,omitempty"`
	Version      string                `json:"version"`
	Protocol     string                `json:"protocol"`
	Provider     string                `json:"provider,omitempty"`
	Kinds        []pluginprotocol.Kind `json:"kinds"`
	Capabilities []string              `json:"capabilities"`
	Executable   string                `json:"executable,omitempty"`
	Artifacts    []PluginArtifact      `json:"artifacts,omitempty"`
	Permissions  []string              `json:"permissions,omitempty"`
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
	path := strings.TrimSpace(manifest.Executable)
	if path == "" {
		for _, artifact := range manifest.Artifacts {
			if artifact.OS == runtime.GOOS && artifact.Arch == runtime.GOARCH && artifact.Executable != "" {
				path = artifact.Executable
				break
			}
		}
	}
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func installPlugin(ctx context.Context, root string, manifest PluginManifest) (string, error) {
	local := pluginExecutable(manifest, root)
	if strings.TrimSpace(local) != "" {
		if info, err := os.Stat(local); err == nil && !info.IsDir() {
			return local, nil
		}
	}
	artifact, ok := pluginArtifactForHost(manifest)
	if !ok || strings.TrimSpace(artifact.URL) == "" {
		return "", nil
	}
	cachePath := filepath.Join(root, ".xallet", "plugins", safePluginPath(manifest.ID), manifest.Version, runtime.GOOS+"-"+runtime.GOARCH, "plugin")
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
	digest := sha256.Sum256(payload)
	if fmt.Sprintf("%x", digest) != expected {
		return fmt.Errorf("sha256 mismatch")
	}
	return nil
}

func safePluginPath(id string) string {
	return strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(strings.TrimSpace(id))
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
