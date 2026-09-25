package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// newProcessInterfacePlugin adapts a registry-selected Package process to
// the public HTTP Interface Package seam. It is intentionally opt-in: the
// built-in Interfaces remain the default until a composition selects a
// manifest with kind=interface and an HTTP prefix.
func newProcessInterfacePlugin(manifest PluginManifest, process *ProcessPlugin) (InterfacePlugin, error) {
	if process == nil {
		return nil, errors.New("Interface Package process is required")
	}
	prefix, err := interfacePrefix(manifest)
	if err != nil {
		return nil, err
	}
	descriptor := httpinterface.Descriptor{ID: manifest.ID, Version: manifest.Version, Prefix: prefix}
	return httpinterface.NewProcessPlugin(descriptor, func(ctx context.Context, request interfaceprotocol.Request) (interfaceprotocol.Response, error) {
		payload, err := json.Marshal(request)
		if err != nil {
			return interfaceprotocol.ErrorResponse(request, err), err
		}
		result, err := process.Invoke(ctx, PluginInvocation{
			Operation: pluginprotocol.OperationInterfaceHTTP,
			RequestID: request.RequestID,
			Kind:      pluginprotocol.KindInterface,
			PackageID: manifest.ID,
			Intent:    payload,
		})
		if err != nil {
			return interfaceprotocol.ErrorResponse(request, err), err
		}
		if len(result.Payload) == 0 {
			err := errors.New("Interface Package returned an empty HTTP response")
			return interfaceprotocol.ErrorResponse(request, err), err
		}
		var response interfaceprotocol.Response
		if err := json.Unmarshal(result.Payload, &response); err != nil {
			return interfaceprotocol.ErrorResponse(request, fmt.Errorf("decode Interface response: %w", err)), err
		}
		if err := response.Validate(request); err != nil {
			return interfaceprotocol.ErrorResponse(request, err), err
		}
		return response, nil
	}), nil
}

func interfacePrefix(manifest PluginManifest) (string, error) {
	if !containsPluginKind(manifest.Kinds, pluginprotocol.KindInterface) {
		return "", fmt.Errorf("Package %s is not an Interface Package", manifest.ID)
	}
	var config struct {
		Prefix string `json:"prefix"`
	}
	if len(manifest.Config) > 0 && string(manifest.Config) != "null" {
		if err := json.Unmarshal(manifest.Config, &config); err != nil {
			return "", fmt.Errorf("Interface Package %s config: %w", manifest.ID, err)
		}
	}
	prefix := strings.TrimRight(strings.TrimSpace(config.Prefix), "/")
	if prefix == "" || !strings.HasPrefix(prefix, "/") || path.Clean(prefix) != prefix || strings.ContainsAny(prefix, "?&#%{}\\ \t\r\n") {
		return "", fmt.Errorf("Interface Package %s requires a valid config.prefix", manifest.ID)
	}
	if prefix == "/api" || strings.HasPrefix(prefix, "/api/") {
		return "", fmt.Errorf("Interface Package %s prefix uses the retired /api namespace", manifest.ID)
	}
	for _, reserved := range []string{"/healthz", "/.well-known/xallet-node", peerGatewayBasePath, snapshotHandoffBasePath, peerPairingClaimPath, guestInventoryBasePath, linkCommandBasePath} {
		if prefix == reserved || strings.HasPrefix(prefix, reserved+"/") {
			return "", fmt.Errorf("Interface Package %s prefix overlaps core transport %s", manifest.ID, reserved)
		}
	}
	return prefix, nil
}

// Validate the selected set before installing or stopping any Package. Interface
// kinds without a prefix can expose other protocols and do not mount HTTP.
func validateInterfaceSelection(manifests []PluginManifest) error {
	owners := make(map[string]string)
	for _, manifest := range manifests {
		if !containsPluginKind(manifest.Kinds, pluginprotocol.KindInterface) {
			continue
		}
		var config map[string]json.RawMessage
		if len(manifest.Config) > 0 {
			if err := json.Unmarshal(manifest.Config, &config); err != nil {
				return fmt.Errorf("Interface Package %s config: %w", manifest.ID, err)
			}
		}
		if _, httpInterface := config["prefix"]; !httpInterface {
			continue
		}
		prefix, err := interfacePrefix(manifest)
		if err != nil {
			return err
		}
		if owner, exists := owners[prefix]; exists {
			return fmt.Errorf("Interface Packages %s and %s select the same HTTP prefix %s", owner, manifest.ID, prefix)
		}
		owners[prefix] = manifest.ID
	}
	return nil
}

var _ httpinterface.Plugin = httpinterface.NewProcessPlugin(httpinterface.Descriptor{}, nil)
