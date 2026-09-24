package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"

	extension "github.com/akive/xallet/backend/protocol/extension"
	"gopkg.in/yaml.v3"
)

// ExtensionManifest is a declarative platform contribution, not a Computer
// Package manifest. It deliberately has no Package roles, provider lifecycle,
// or graph relationships.
type ExtensionManifest struct {
	APIVersion    string                   `json:"apiVersion" yaml:"apiVersion"`
	Kind          string                   `json:"kind" yaml:"kind"`
	ID            string                   `json:"id" yaml:"id"`
	Version       string                   `json:"version" yaml:"version"`
	Default       bool                     `json:"default,omitempty" yaml:"default,omitempty"`
	Driver        string                   `json:"driver,omitempty" yaml:"driver,omitempty"`
	Platforms     []string                 `json:"platforms,omitempty" yaml:"platforms,omitempty"`
	Contributions []extension.Contribution `json:"contributions" yaml:"contributions"`
	Modes         []extension.Mode         `json:"modes" yaml:"modes"`
	Executable    string                   `json:"executable,omitempty" yaml:"executable,omitempty"`
	Args          []string                 `json:"args,omitempty" yaml:"args,omitempty"`
	Artifacts     []ExtensionArtifact      `json:"artifacts,omitempty" yaml:"artifacts,omitempty"`
	ConfigSchema  json.RawMessage          `json:"configSchema,omitempty" yaml:"configSchema,omitempty"`
}

// ExtensionArtifact identifies a platform build of a process-backed platform
// extension. Remote artifacts are always content-addressed by SHA-256 before
// the Kernel will execute them.
type ExtensionArtifact struct {
	OS         string `json:"os,omitempty" yaml:"os,omitempty"`
	Arch       string `json:"arch,omitempty" yaml:"arch,omitempty"`
	URL        string `json:"url,omitempty" yaml:"url,omitempty"`
	SHA256     string `json:"sha256,omitempty" yaml:"sha256,omitempty"`
	Executable string `json:"executable,omitempty" yaml:"executable,omitempty"`
}

func (m ExtensionManifest) Descriptor() extension.Descriptor {
	return extension.Descriptor{Protocol: m.APIVersion, ID: m.ID, Version: m.Version, Contributions: append([]extension.Contribution(nil), m.Contributions...), Modes: append([]extension.Mode(nil), m.Modes...), Platforms: append([]string(nil), m.Platforms...)}
}

func validateExtensionManifest(manifest ExtensionManifest) error {
	if manifest.APIVersion != extension.Version || manifest.Kind != "PlatformExtension" {
		return fmt.Errorf("extension manifest %q has unsupported apiVersion or kind", manifest.ID)
	}
	if err := manifest.Descriptor().Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(manifest.Driver) != "" && !extensionIdentifier(manifest.Driver) {
		return fmt.Errorf("extension manifest %s has an invalid driver", manifest.ID)
	}
	for _, mode := range manifest.Modes {
		if mode == extension.ModeProcessIPC && strings.TrimSpace(manifest.Executable) == "" && !extensionHasArtifactExecutable(manifest) {
			return fmt.Errorf("extension manifest %s requires executable for process-ipc", manifest.ID)
		}
	}
	for _, artifact := range manifest.Artifacts {
		if err := validatePluginChecksum(artifact.SHA256); err != nil {
			return fmt.Errorf("extension manifest %s artifact: %w", manifest.ID, err)
		}
		if strings.TrimSpace(artifact.URL) != "" && strings.TrimSpace(artifact.SHA256) == "" {
			return fmt.Errorf("extension manifest %s remote artifact requires sha256", manifest.ID)
		}
		if strings.TrimSpace(artifact.Executable) != "" && filepath.Base(artifact.Executable) != artifact.Executable {
			return fmt.Errorf("extension manifest %s artifact executable must be a filename", manifest.ID)
		}
		if strings.TrimSpace(manifest.Executable) != "" && strings.TrimSpace(artifact.Executable) != "" && manifest.Executable != artifact.Executable {
			return fmt.Errorf("extension manifest %s executable conflicts with its artifact executable", manifest.ID)
		}
	}
	if len(manifest.ConfigSchema) > 0 {
		var schema map[string]json.RawMessage
		if !json.Valid(manifest.ConfigSchema) || json.Unmarshal(manifest.ConfigSchema, &schema) != nil || schema["type"] == nil {
			return fmt.Errorf("extension manifest %s configSchema must be a JSON schema object", manifest.ID)
		}
	}
	return nil
}

func extensionIdentifier(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, " \t\r\n\\/")
}

func extensionHasArtifactExecutable(manifest ExtensionManifest) bool {
	for _, artifact := range manifest.Artifacts {
		if strings.TrimSpace(artifact.Executable) != "" {
			return true
		}
	}
	return false
}

func extensionArtifactForHost(manifest ExtensionManifest) (ExtensionArtifact, bool) {
	for _, artifact := range manifest.Artifacts {
		if artifact.OS == goruntime.GOOS && artifact.Arch == goruntime.GOARCH {
			return artifact, true
		}
	}
	return ExtensionArtifact{}, false
}

func extensionArtifactCachePath(root string, manifest ExtensionManifest, artifact ExtensionArtifact) (string, error) {
	if strings.TrimSpace(manifest.ID) == "" || strings.TrimSpace(manifest.Version) == "" || strings.TrimSpace(artifact.SHA256) == "" {
		return "", fmt.Errorf("extension artifact cache requires id, version, and sha256")
	}
	id := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(manifest.ID))))
	return filepath.Join(root, ".xallet", "extensions", fmt.Sprintf("%x", id), strings.ToLower(strings.TrimSpace(artifact.SHA256)), goruntime.GOOS+"-"+goruntime.GOARCH, "extension"), nil
}

// validateExtensionConfig intentionally supports the conservative subset used
// by the first registry: an object, declared properties, and
// additionalProperties. A manifest may opt into a richer validator only when
// its contribution contract introduces one; unknown configuration is never
// passed through to a binding.
func validateExtensionConfig(manifest ExtensionManifest, raw json.RawMessage) error {
	if len(manifest.ConfigSchema) == 0 {
		if len(raw) == 0 || string(raw) == "{}" {
			return nil
		}
		return fmt.Errorf("extension %s does not accept configuration", manifest.ID)
	}
	var schema struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(manifest.ConfigSchema, &schema); err != nil || schema.Type != "object" {
		return fmt.Errorf("extension %s has an unsupported config schema", manifest.ID)
	}
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(raw, &config); err != nil {
		return fmt.Errorf("extension %s config must be an object", manifest.ID)
	}
	if schema.AdditionalProperties != nil && !*schema.AdditionalProperties {
		for key := range config {
			if _, found := schema.Properties[key]; !found {
				return fmt.Errorf("extension %s config property %q is not declared", manifest.ID, key)
			}
		}
	}
	for _, key := range schema.Required {
		if _, found := config[key]; !found {
			return fmt.Errorf("extension %s config property %q is required", manifest.ID, key)
		}
	}
	for key, value := range config {
		property, declared := schema.Properties[key]
		if !declared {
			continue
		}
		var propertySchema struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(property, &propertySchema); err != nil || propertySchema.Type == "" {
			return fmt.Errorf("extension %s config property %q has an unsupported schema", manifest.ID, key)
		}
		var decoded any
		_ = json.Unmarshal(value, &decoded)
		valid := (propertySchema.Type == "string" && func() bool { _, ok := decoded.(string); return ok }()) || (propertySchema.Type == "boolean" && func() bool { _, ok := decoded.(bool); return ok }()) || (propertySchema.Type == "number" && func() bool { _, ok := decoded.(float64); return ok }()) || (propertySchema.Type == "integer" && func() bool { n, ok := decoded.(float64); return ok && n == float64(int64(n)) }())
		if !valid {
			return fmt.Errorf("extension %s config property %q must be %s", manifest.ID, key, propertySchema.Type)
		}
	}
	return nil
}

type ExtensionRegistrySource interface {
	LoadExtensions(context.Context) ([]ExtensionManifest, error)
}

func (s FilesystemRegistrySource) LoadExtensions(_ context.Context) ([]ExtensionManifest, error) {
	return loadExtensionEntriesFromFilesystem(s.Root)
}

func (s BundleRegistrySource) LoadExtensions(_ context.Context) ([]ExtensionManifest, error) {
	if len(s.Extensions) > 0 {
		return append([]ExtensionManifest(nil), s.Extensions...), nil
	}
	if strings.TrimSpace(s.Path) == "" {
		return []ExtensionManifest{}, nil
	}
	payload, err := os.ReadFile(s.Path)
	if err != nil {
		return nil, fmt.Errorf("read registry bundle %s: %w", s.Path, err)
	}
	bundle, err := parseRegistryBundle(payload, s.Path)
	if err != nil {
		return nil, err
	}
	return bundle.Extensions, nil
}

func (s RemoteRegistrySource) LoadExtensions(ctx context.Context) ([]ExtensionManifest, error) {
	if strings.TrimSpace(s.URL) == "" {
		return []ExtensionManifest{}, nil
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
	return bundle.Extensions, nil
}

func loadExtensionEntriesFromFilesystem(root string) ([]ExtensionManifest, error) {
	matches := []string{}
	for _, pattern := range []string{"*.xallet.yaml", "*.xallet.yml"} {
		found, err := filepath.Glob(filepath.Join(root, "infra", "registry", "extensions", pattern))
		if err != nil {
			return nil, err
		}
		matches = append(matches, found...)
	}
	sort.Strings(matches)
	entries := make([]ExtensionManifest, 0, len(matches))
	for _, path := range matches {
		payload, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		entry, err := parseExtensionManifest(payload, path)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func parseExtensionManifest(payload []byte, source string) (ExtensionManifest, error) {
	var document any
	if err := yaml.Unmarshal(payload, &document); err != nil {
		return ExtensionManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return ExtensionManifest{}, fmt.Errorf("%s: normalize YAML: %w", source, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.DisallowUnknownFields()
	var manifest ExtensionManifest
	if err := decoder.Decode(&manifest); err != nil {
		return ExtensionManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	if err := validateExtensionManifest(manifest); err != nil {
		return ExtensionManifest{}, fmt.Errorf("%s: %w", source, err)
	}
	return manifest, nil
}
