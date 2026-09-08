package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	Platforms     []string                 `json:"platforms,omitempty" yaml:"platforms,omitempty"`
	Contributions []extension.Contribution `json:"contributions" yaml:"contributions"`
	Modes         []extension.Mode         `json:"modes" yaml:"modes"`
	ConfigSchema  json.RawMessage          `json:"configSchema,omitempty" yaml:"configSchema,omitempty"`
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
	if len(manifest.ConfigSchema) > 0 {
		var schema map[string]json.RawMessage
		if !json.Valid(manifest.ConfigSchema) || json.Unmarshal(manifest.ConfigSchema, &schema) != nil || schema["type"] == nil {
			return fmt.Errorf("extension manifest %s configSchema must be a JSON schema object", manifest.ID)
		}
	}
	return nil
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
