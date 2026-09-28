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

	extension "github.com/xallet/xallet/protocol/extension"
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
		if _, err := parseExtensionConfigSchema(manifest); err != nil {
			return err
		}
	}
	return nil
}

// extensionConfigSchema is the deliberately small schema subset accepted by
// the first extension registry. Keeping the shape explicit avoids treating a
// generic JSON Schema document as validated when the host only understands a
// handful of its rules.
type extensionConfigSchema struct {
	Properties map[string]string
	Required   map[string]struct{}
}

// parseExtensionConfigSchema accepts only an object with declared primitive
// properties, an optional required list, and additionalProperties: false.
// Unknown schema keywords are rejected rather than silently ignored.
func parseExtensionConfigSchema(manifest ExtensionManifest) (extensionConfigSchema, error) {
	var raw map[string]json.RawMessage
	if !json.Valid(manifest.ConfigSchema) || json.Unmarshal(manifest.ConfigSchema, &raw) != nil || raw == nil {
		return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema must be a JSON schema object", manifest.ID)
	}
	for key := range raw {
		switch key {
		case "type", "properties", "required", "additionalProperties":
		default:
			return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema keyword %q is unsupported", manifest.ID, key)
		}
	}
	var schemaType string
	if value, found := raw["type"]; !found || json.Unmarshal(value, &schemaType) != nil || schemaType != "object" {
		return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema type must be object", manifest.ID)
	}
	additional, found := raw["additionalProperties"]
	if !found {
		return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema must set additionalProperties to false", manifest.ID)
	}
	var additionalProperties bool
	if string(additional) == "null" || json.Unmarshal(additional, &additionalProperties) != nil || additionalProperties {
		return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema must set additionalProperties to false", manifest.ID)
	}

	schema := extensionConfigSchema{Properties: map[string]string{}, Required: map[string]struct{}{}}
	if value, found := raw["properties"]; found {
		var properties map[string]json.RawMessage
		if json.Unmarshal(value, &properties) != nil || properties == nil {
			return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema properties must be an object", manifest.ID)
		}
		for name, propertyRaw := range properties {
			if strings.TrimSpace(name) == "" {
				return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema property names must not be empty", manifest.ID)
			}
			var property map[string]json.RawMessage
			if json.Unmarshal(propertyRaw, &property) != nil || property == nil {
				return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema property %q must be an object", manifest.ID, name)
			}
			for keyword := range property {
				if keyword != "type" {
					return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema property %q keyword %q is unsupported", manifest.ID, name, keyword)
				}
			}
			var propertyType string
			if value, found := property["type"]; !found || json.Unmarshal(value, &propertyType) != nil || !supportedExtensionConfigType(propertyType) {
				return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema property %q has an unsupported type", manifest.ID, name)
			}
			schema.Properties[name] = propertyType
		}
	}
	if value, found := raw["required"]; found {
		var required []string
		if string(value) == "null" || json.Unmarshal(value, &required) != nil || required == nil {
			return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema required must be an array of property names", manifest.ID)
		}
		for _, name := range required {
			if _, declared := schema.Properties[name]; !declared {
				return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema requires undeclared property %q", manifest.ID, name)
			}
			if _, duplicate := schema.Required[name]; duplicate {
				return extensionConfigSchema{}, fmt.Errorf("extension manifest %s configSchema requires property %q more than once", manifest.ID, name)
			}
			schema.Required[name] = struct{}{}
		}
	}
	return schema, nil
}

func supportedExtensionConfigType(value string) bool {
	switch value {
	case "string", "boolean", "number", "integer":
		return true
	default:
		return false
	}
}

// validateExtensionConfig validates non-secret selection configuration against
// the narrow, strict subset above. Unknown values are never passed through to
// an extension binding.
func validateExtensionConfig(manifest ExtensionManifest, raw json.RawMessage) error {
	if len(manifest.ConfigSchema) == 0 {
		if len(raw) == 0 || string(raw) == "{}" {
			return nil
		}
		return fmt.Errorf("extension %s does not accept configuration", manifest.ID)
	}
	schema, err := parseExtensionConfigSchema(manifest)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(raw, &config); err != nil || config == nil {
		return fmt.Errorf("extension %s config must be an object", manifest.ID)
	}
	for key, value := range config {
		propertyType, found := schema.Properties[key]
		if !found {
			return fmt.Errorf("extension %s config property %q is not declared", manifest.ID, key)
		}
		if !extensionConfigValueMatches(value, propertyType) {
			return fmt.Errorf("extension %s config property %q must be %s", manifest.ID, key, propertyType)
		}
	}
	for key := range schema.Required {
		if _, found := config[key]; !found {
			return fmt.Errorf("extension %s config property %q is required", manifest.ID, key)
		}
	}
	return nil
}

func extensionConfigValueMatches(raw json.RawMessage, propertyType string) bool {
	if !json.Valid(raw) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return false
	}
	switch propertyType {
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number":
		_, ok := value.(json.Number)
		return ok
	case "integer":
		number, ok := value.(json.Number)
		return ok && !strings.ContainsAny(number.String(), ".eE")
	default:
		return false
	}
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
