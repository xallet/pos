package runtime

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func ResolveDevContainerApplicationSpec(workload Manifest, driver *Driver) (ApplicationSpec, error) {
	dc := driver.DevContainer
	if dc == nil {
		return ApplicationSpec{}, errors.New("devcontainer spec is nil")
	}

	image := dc.OverrideImage
	if image == "" {
		image = dc.Image
	}

	var build *ImageBuildSpec
	if dc.Build != nil && image == "" {
		context := strings.TrimSpace(dc.Build.Context)
		if context == "" {
			context = "."
		}
		file := strings.TrimSpace(dc.Build.Dockerfile)
		if file == "" {
			file = "Containerfile"
		}
		build = &ImageBuildSpec{
			Context:  context,
			File:     file,
			Target:   strings.TrimSpace(dc.Build.Target),
			Args:     maps.Clone(dc.Build.Args),
			Platform: driver.Platform,
		}
		if build.Args == nil {
			build.Args = map[string]string{}
		}
		image = workload.ID + "-devcontainer:latest"
	}

	environment := maps.Clone(dc.ContainerEnv)
	if environment == nil {
		environment = map[string]string{}
	}

	user := dc.ContainerUser
	if user == "" {
		user = dc.RemoteUser
	}

	workingDir := dc.WorkspaceFolder
	if workingDir == "" {
		workingDir = "/workspaces/" + workload.ID
	}

	volumes := []VolumeSpec{}
	for _, mount := range dc.Mounts {
		volumes = append(volumes, VolumeSpec{
			Source:    strings.TrimSpace(mount.Source),
			Target:    strings.TrimSpace(mount.Target),
			Type:      strings.TrimSpace(mount.Type),
			ReadOnly:  mount.ReadOnly,
			Lifecycle: "application",
		})
	}
	if dc.WorkspaceMount != "" {
		ws := parseWorkspaceMount(dc.WorkspaceMount)
		if ws != nil {
			found := false
			for _, v := range volumes {
				if v.Target == ws.Target {
					found = true
					break
				}
			}
			if !found {
				volumes = append(volumes, *ws)
			}
		}
	}

	endpoints := map[string]EndpointSpec{}
	if dc.AppPort > 0 {
		endpoints["app"] = EndpointSpec{
			Target:     dc.AppPort,
			Protocol:   "tcp",
			Visibility: "application",
		}
	}

	portSet := map[int]string{}
	for name, ep := range endpoints {
		portSet[ep.Target] = name
	}
	for _, fp := range dc.ForwardPorts {
		switch v := fp.(type) {
		case int:
			port := v
			name := fmt.Sprintf("port-%d", port)
			if existing, ok := portSet[port]; ok {
				name = existing
			}
			endpoints[name] = EndpointSpec{
				Target:     port,
				Protocol:   "tcp",
				Visibility: "application",
			}
			portSet[port] = name
		case float64:
			port := int(v)
			name := fmt.Sprintf("port-%d", port)
			if existing, ok := portSet[port]; ok {
				name = existing
			}
			endpoints[name] = EndpointSpec{
				Target:     port,
				Protocol:   "tcp",
				Visibility: "application",
			}
			portSet[port] = name
		case string:
			parts := strings.SplitN(v, ":", 2)
			port := 0
			name := parts[0]
			if len(parts) == 2 {
				port, _ = strconv.Atoi(parts[1])
			}
			if port > 0 {
				endpoints[name] = EndpointSpec{
					Target:     port,
					Protocol:   "tcp",
					Visibility: "application",
				}
				portSet[port] = name
			}
		}
	}

	postCreateCommands := []string{}
	for featureID, ref := range dc.Features {
		scripts, err := resolveFeatureScripts(featureID, ref)
		if err != nil {
			return ApplicationSpec{}, fmt.Errorf("resolve feature %s: %w", featureID, err)
		}
		for _, script := range scripts {
			postCreateCommands = append(postCreateCommands, script.Content)
		}
	}
	postCreateCommands = append(postCreateCommands, dc.PostCreateCommand...)

	postStartCommands := append([]string(nil), postCreateCommands...)
	postStartCommands = append(postStartCommands, dc.PostStartCommand...)

	service := ApplicationService{
		Image:             image,
		Build:             build,
		PullPolicy:        "always",
		Platform:          driver.Platform,
		Replicas:          1,
		Environment:       environment,
		Volumes:           volumes,
		Networks:          []string{},
		User:              user,
		WorkingDir:        workingDir,
		ReadOnly:          false,
		Init:              dc.Init,
		Privileged:        dc.Privileged,
		CapAdd:            append([]string(nil), dc.CapAdd...),
		SecurityOpt:       append([]string(nil), dc.SecurityOpt...),
		RunArgs:           append([]string(nil), dc.RunArgs...),
		PreStartCommands:  append([]string(nil), dc.OnCreateCommand...),
		PostStartCommands: postStartCommands,
		Extension: ApplicationServiceExtension{
			Engine: EnginePlacement{
				Pin: EngineDocker,
			},
			Endpoints: endpoints,
		},
	}

	if dc.OverrideCommand {
		service.Command = nil
	} else {
		service.Command = []string{}
	}

	if dc.Entrypoint != "" {
		service.Command = []string{dc.Entrypoint}
	}

	return ApplicationSpec{
		Name:     workload.ID,
		Services: map[string]ApplicationService{"main": service},
	}, nil
}

func parseWorkspaceMount(mount string) *VolumeSpec {
	parts := strings.Split(mount, ",")
	var source, target, mtype string
	for _, part := range parts {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(kv[0])) {
		case "source":
			source = kv[1]
		case "target":
			target = kv[1]
		case "type":
			mtype = kv[1]
		}
	}
	if target == "" {
		return nil
	}
	return &VolumeSpec{
		Source: source,
		Target: target,
		Type:   mtype,
	}
}

type FeatureScript struct {
	ID      string
	Content string
}

func resolveFeatureScripts(featureID string, ref DevContainerFeatureRef) ([]FeatureScript, error) {
	source := ref.Source
	if source == "" {
		source = featureID
	}
	// Relative paths (./x, ../x) and bare feature names resolve to local
	// .devcontainer/ folders; anything with a registry-like slash is OCI.
	if strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") || !strings.Contains(source, "/") {
		return resolveLocalFeature(source)
	}
	return resolveOCIFeature(ref)
}

func resolveOCIFeature(ref DevContainerFeatureRef) ([]FeatureScript, error) {
	return nil, fmt.Errorf("OCI feature %s requires feature registry implementation (Phase 2)", ref.Source)
}

func resolveLocalFeature(source string) ([]FeatureScript, error) {
	featurePath := filepath.Join(".devcontainer", source)
	if _, err := os.Stat(featurePath); err != nil {
		return nil, fmt.Errorf("local feature %s not found at %s", source, featurePath)
	}
	installScript := filepath.Join(featurePath, "install.sh")
	content, err := os.ReadFile(installScript)
	if err != nil {
		return nil, fmt.Errorf("read feature install script: %w", err)
	}
	return []FeatureScript{{ID: source, Content: string(content)}}, nil
}

func devcontainerEndpointsEqual(left, right map[string]EndpointSpec) bool {
	if len(left) != len(right) {
		return false
	}
	for key, leftEndpoint := range left {
		rightEndpoint, ok := right[key]
		if !ok {
			return false
		}
		if leftEndpoint.Target != rightEndpoint.Target ||
			leftEndpoint.Published != rightEndpoint.Published ||
			leftEndpoint.Protocol != rightEndpoint.Protocol ||
			leftEndpoint.Visibility != rightEndpoint.Visibility ||
			leftEndpoint.Capability != rightEndpoint.Capability {
			return false
		}
	}
	return true
}

func devcontainerVolumesEqual(left, right []VolumeSpec) bool {
	if len(left) != len(right) {
		return false
	}
	sort.Slice(left, func(i, j int) bool { return left[i].Target < left[j].Target })
	sort.Slice(right, func(i, j int) bool { return right[i].Target < right[j].Target })
	for i := range left {
		if left[i].Source != right[i].Source ||
			left[i].Target != right[i].Target ||
			left[i].Type != right[i].Type ||
			left[i].ReadOnly != right[i].ReadOnly ||
			left[i].Lifecycle != right[i].Lifecycle {
			return false
		}
	}
	return true
}
