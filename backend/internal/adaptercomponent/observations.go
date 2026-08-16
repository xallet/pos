package adaptercomponent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

// TerraformObservation reduces `terraform show -json` output to a stable
// resource summary. Sensitive outputs are never used as endpoints.
func TerraformObservation(payload []byte) pluginprotocol.Result {
	type output struct {
		Sensitive bool `json:"sensitive"`
		Value     any  `json:"value"`
	}
	type resource struct {
		Address string `json:"address"`
	}
	type module struct {
		Resources    []resource `json:"resources"`
		ChildModules []module   `json:"child_modules"`
	}
	var document struct {
		Values struct {
			Outputs    map[string]output `json:"outputs"`
			RootModule module            `json:"root_module"`
		} `json:"values"`
	}
	if err := json.Unmarshal(payload, &document); err != nil {
		return pluginprotocol.Result{Status: "accepted", Message: "terraform state observed; output could not be normalized", Output: string(payload)}
	}
	nativeIDs := []string{}
	var collect func(module)
	collect = func(value module) {
		for _, resource := range value.Resources {
			if strings.TrimSpace(resource.Address) != "" {
				nativeIDs = append(nativeIDs, resource.Address)
			}
		}
		for _, child := range value.ChildModules {
			collect(child)
		}
	}
	collect(document.Values.RootModule)
	sort.Strings(nativeIDs)
	endpoint := ""
	for name, output := range document.Values.Outputs {
		if output.Sensitive || !looksLikeEndpoint(name) {
			continue
		}
		if value, ok := output.Value.(string); ok && strings.TrimSpace(value) != "" {
			endpoint = value
			break
		}
	}
	result := pluginprotocol.Result{
		Status:   "running",
		Message:  fmt.Sprintf("terraform observed %d resources", len(nativeIDs)),
		Endpoint: endpoint,
		Observation: &pluginprotocol.Observation{
			ResourceCount: len(nativeIDs),
			DesiredCount:  len(nativeIDs),
			ReadyCount:    len(nativeIDs),
			NativeIDs:     nativeIDs,
		},
	}
	if len(nativeIDs) > 0 {
		result.NativeID = nativeIDs[0]
	}
	return result
}

// KubernetesObservation reduces `kubectl get -o json` output to portable
// resource and readiness counts while retaining provider-native UIDs.
func KubernetesObservation(payload []byte) pluginprotocol.Result {
	var document map[string]any
	if err := json.Unmarshal(payload, &document); err != nil {
		return pluginprotocol.Result{Status: "accepted", Message: "kubernetes state observed; output could not be normalized", Output: string(payload)}
	}
	objects := []map[string]any{}
	if items, ok := document["items"].([]any); ok {
		for _, item := range items {
			if value, ok := item.(map[string]any); ok {
				objects = append(objects, value)
			}
		}
	} else {
		objects = append(objects, document)
	}
	nativeIDs := []string{}
	desired, ready := 0, 0
	endpoint := ""
	for _, object := range objects {
		identity := kubernetesIdentity(object)
		if identity != "" {
			nativeIDs = append(nativeIDs, identity)
		}
		desiredCount, readyCount := kubernetesReadiness(object)
		desired += desiredCount
		ready += readyCount
		if endpoint == "" {
			endpoint = kubernetesEndpoint(object)
		}
	}
	sort.Strings(nativeIDs)
	result := pluginprotocol.Result{
		Status:   "running",
		Message:  fmt.Sprintf("kubernetes observed %d resources", len(objects)),
		Endpoint: endpoint,
		Observation: &pluginprotocol.Observation{
			ResourceCount: len(objects),
			DesiredCount:  desired,
			ReadyCount:    ready,
			NativeIDs:     nativeIDs,
		},
	}
	if len(nativeIDs) > 0 {
		result.NativeID = nativeIDs[0]
	}
	return result
}

func looksLikeEndpoint(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "url") || strings.Contains(name, "endpoint") || strings.Contains(name, "host") || strings.Contains(name, "domain")
}

func kubernetesIdentity(object map[string]any) string {
	metadata, _ := object["metadata"].(map[string]any)
	if uid, _ := metadata["uid"].(string); strings.TrimSpace(uid) != "" {
		return uid
	}
	kind, _ := object["kind"].(string)
	name, _ := metadata["name"].(string)
	namespace, _ := metadata["namespace"].(string)
	if name == "" {
		return ""
	}
	if namespace != "" {
		return strings.Trim(strings.Join([]string{kind, namespace, name}, "/"), "/")
	}
	return strings.Trim(strings.Join([]string{kind, name}, "/"), "/")
}

func kubernetesReadiness(object map[string]any) (int, int) {
	spec, _ := object["spec"].(map[string]any)
	status, _ := object["status"].(map[string]any)
	desired := numberValue(spec["replicas"])
	if desired == 0 {
		desired = numberValue(status["replicas"])
	}
	if desired == 0 {
		desired = 1
	}
	ready := numberValue(status["readyReplicas"])
	if ready == 0 {
		ready = numberValue(status["availableReplicas"])
	}
	if ready == 0 && strings.EqualFold(stringValue(status["phase"]), "Running") {
		ready = 1
	}
	return desired, ready
}

func kubernetesEndpoint(object map[string]any) string {
	status, _ := object["status"].(map[string]any)
	loadBalancer, _ := status["loadBalancer"].(map[string]any)
	ingress, _ := loadBalancer["ingress"].([]any)
	for _, item := range ingress {
		value, _ := item.(map[string]any)
		for _, key := range []string{"hostname", "ip"} {
			if endpoint := stringValue(value[key]); endpoint != "" {
				return endpoint
			}
		}
	}
	return ""
}

func numberValue(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	default:
		return 0
	}
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
