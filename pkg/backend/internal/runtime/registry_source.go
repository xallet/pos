package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// RegistrySourceKind identifies where service definitions are resolved from.
// Filesystem is the development default; bundle and remote are suitable for
// packaged applications and deployed control planes respectively.
type RegistrySourceKind string

const (
	RegistrySourceFilesystem RegistrySourceKind = "filesystem"
	RegistrySourceBundle     RegistrySourceKind = "bundle"
	RegistrySourceRemote     RegistrySourceKind = "remote"
)

// RegistrySource resolves provider-neutral service definitions into registry
// documents. Runtime reconciliation only consumes the resulting Catalog.
type RegistrySource interface {
	Load(context.Context) ([]RegistryManifest, error)
	Description() string
}

type RegistryBundle struct {
	Schema     string              `json:"schema"`
	Source     string              `json:"source,omitempty"`
	FetchedAt  string              `json:"fetchedAt,omitempty"`
	Services   []RegistryManifest  `json:"services"`
	Plugins    []PluginManifest    `json:"plugins,omitempty"`
	Extensions []ExtensionManifest `json:"extensions,omitempty"`
}

type FilesystemRegistrySource struct {
	Root string
}

func (s FilesystemRegistrySource) Load(_ context.Context) ([]RegistryManifest, error) {
	return loadRegistryEntriesFromFilesystem(s.Root)
}

func (s FilesystemRegistrySource) Description() string {
	return "filesystem:" + filepath.Join(s.Root, "infra", "registry", "services")
}

type BundleRegistrySource struct {
	Path       string
	Entries    []RegistryManifest
	Plugins    []PluginManifest
	Extensions []ExtensionManifest
}

func (s BundleRegistrySource) Load(_ context.Context) ([]RegistryManifest, error) {
	if len(s.Entries) > 0 {
		return append([]RegistryManifest(nil), s.Entries...), nil
	}
	if strings.TrimSpace(s.Path) == "" {
		return nil, fmt.Errorf("registry bundle source requires a path or entries")
	}
	payload, err := os.ReadFile(s.Path)
	if err != nil {
		return nil, fmt.Errorf("read registry bundle %s: %w", s.Path, err)
	}
	bundle, err := parseRegistryBundle(payload, s.Path)
	if err != nil {
		return nil, err
	}
	return bundle.Services, nil
}

func (s BundleRegistrySource) Description() string {
	if s.Path != "" {
		return "bundle:" + s.Path
	}
	return "bundle:embedded"
}

type RemoteRegistrySource struct {
	URL    string
	Client *http.Client
}

func (s RemoteRegistrySource) Load(ctx context.Context) ([]RegistryManifest, error) {
	if strings.TrimSpace(s.URL) == "" {
		return nil, fmt.Errorf("remote registry source requires a URL")
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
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
	bundle, err := parseRegistryBundle(payload, s.URL)
	if err != nil {
		return nil, err
	}
	return bundle.Services, nil
}

func (s RemoteRegistrySource) Description() string {
	return "remote:" + s.URL
}

type RegistrySourceConfig struct {
	Kind       RegistrySourceKind
	Root       string
	URL        string
	BundlePath string
}

func NewRegistrySourceFromEnv(root string) (RegistrySource, error) {
	if configuredRoot := strings.TrimSpace(os.Getenv("XALLET_REGISTRY_ROOT")); configuredRoot != "" {
		root = configuredRoot
	}
	kind := RegistrySourceKind(strings.ToLower(strings.TrimSpace(os.Getenv("XALLET_REGISTRY_SOURCE"))))
	if kind == "" {
		kind = RegistrySourceFilesystem
	}
	config := RegistrySourceConfig{
		Kind:       kind,
		Root:       root,
		URL:        strings.TrimSpace(os.Getenv("XALLET_REGISTRY_URL")),
		BundlePath: strings.TrimSpace(os.Getenv("XALLET_REGISTRY_BUNDLE")),
	}
	if config.BundlePath != "" && !filepath.IsAbs(config.BundlePath) {
		config.BundlePath = filepath.Join(root, config.BundlePath)
	}
	switch config.Kind {
	case RegistrySourceFilesystem:
		return FilesystemRegistrySource{Root: config.Root}, nil
	case RegistrySourceBundle:
		return BundleRegistrySource{Path: config.BundlePath}, nil
	case RegistrySourceRemote:
		return RemoteRegistrySource{URL: config.URL}, nil
	default:
		return nil, fmt.Errorf("unsupported XALLET_REGISTRY_SOURCE %q", config.Kind)
	}
}

func NewCatalogFromSource(ctx context.Context, source RegistrySource) (Catalog, error) {
	if source == nil {
		return Catalog{}, fmt.Errorf("registry source is required")
	}
	entries, err := source.Load(ctx)
	if err != nil {
		return Catalog{}, fmt.Errorf("load registry from %s: %w", source.Description(), err)
	}
	catalog, err := newCatalogFromRegistryEntries(entries)
	if err != nil {
		return Catalog{}, err
	}
	catalog.registrySource = source.Description()
	if pluginSource, ok := source.(PluginRegistrySource); ok {
		plugins, pluginErr := pluginSource.LoadPlugins(ctx)
		if pluginErr != nil {
			return Catalog{}, fmt.Errorf("load plugins from %s: %w", source.Description(), pluginErr)
		}
		trustPolicy, trustErr := RegistryTrustPolicyFromEnv()
		if trustErr != nil {
			return Catalog{}, fmt.Errorf("load registry trust policy: %w", trustErr)
		}
		if trustErr := trustPolicy.VerifyPluginManifests(plugins); trustErr != nil {
			return Catalog{}, fmt.Errorf("verify plugin registry trust: %w", trustErr)
		}
		catalog.pluginEntries = plugins
		catalog.pluginTrust = trustPolicy
	}
	if extensionSource, ok := source.(ExtensionRegistrySource); ok {
		extensions, extensionErr := extensionSource.LoadExtensions(ctx)
		if extensionErr != nil {
			return Catalog{}, fmt.Errorf("load extensions from %s: %w", source.Description(), extensionErr)
		}
		seen := make(map[string]struct{}, len(extensions))
		for _, extension := range extensions {
			if err := validateExtensionManifest(extension); err != nil {
				return Catalog{}, fmt.Errorf("extension %s: %w", extension.ID, err)
			}
			if _, exists := seen[extension.ID]; exists {
				return Catalog{}, fmt.Errorf("duplicate extension id %q", extension.ID)
			}
			seen[extension.ID] = struct{}{}
		}
		catalog.extensionEntries = extensions
	}
	return catalog, nil
}

func parseRegistryBundle(payload []byte, source string) (RegistryBundle, error) {
	var raw json.RawMessage
	if err := json.Unmarshal(payload, &raw); err != nil {
		var document any
		if yamlErr := yaml.Unmarshal(payload, &document); yamlErr != nil {
			return RegistryBundle{}, fmt.Errorf("%s: parse bundle: %w", source, err)
		}
		normalized, normalizeErr := json.Marshal(document)
		if normalizeErr != nil {
			return RegistryBundle{}, fmt.Errorf("%s: normalize bundle: %w", source, normalizeErr)
		}
		raw = normalized
	}

	if len(raw) > 0 && raw[0] == '[' {
		var services []RegistryManifest
		if err := decodeRegistryJSON(raw, &services); err != nil {
			return RegistryBundle{}, fmt.Errorf("%s: %w", source, err)
		}
		return RegistryBundle{Schema: "xallet.registry.bundle.v1", Source: source, Services: services}, nil
	}
	var bundle RegistryBundle
	if err := decodeRegistryJSON(raw, &bundle); err != nil {
		return RegistryBundle{}, fmt.Errorf("%s: %w", source, err)
	}
	if bundle.Schema != "" && bundle.Schema != "xallet.registry.bundle.v1" {
		return RegistryBundle{}, fmt.Errorf("%s: unsupported registry bundle schema %q", source, bundle.Schema)
	}
	if bundle.Schema == "" {
		bundle.Schema = "xallet.registry.bundle.v1"
	}
	return bundle, nil
}

func decodeRegistryJSON(payload []byte, target any) error {
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
