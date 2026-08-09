package runtime

import (
	"context"
	"encoding/json"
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

func resolveOCIFeatureWithRunner(ctx context.Context, featureID string, ref DevContainerFeatureRef, engines *ContainerEngineRegistry, runner Runner, cacheDir string) ([]FeatureScript, error) {
	source := ref.Source
	if source == "" {
		source = featureID
	}

	image := source
	if ref.Version != "" {
		image = source + ":" + ref.Version
	}

	cachePath := filepath.Join(cacheDir, sanitizeImageRef(image))
	if cached, err := loadCachedFeature(cachePath); err == nil {
		return cached, nil
	}

	engine, ok := pickEngine(engines)
	if !ok {
		return nil, fmt.Errorf("no container engine available for OCI feature %s", image)
	}

	tmpDir, err := os.MkdirTemp("", "xallet-feature-")
	if err != nil {
		return nil, fmt.Errorf("create feature workdir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	if err := engine.Pull(ctx, image, ""); err != nil {
		return nil, fmt.Errorf("pull feature image %s: %w", image, err)
	}

	instance, err := engine.Create(ctx, InstanceSpec{
		Name:    "xallet-feature-" + sanitizeImageRef(image),
		Image:   image,
		Command: []string{"/bin/sh", "-c", "tail -f /dev/null"},
	})
	if err != nil {
		return nil, fmt.Errorf("create feature container %s: %w", image, err)
	}
	defer engine.Remove(ctx, instance)

	if err := engine.Start(ctx, instance); err != nil {
		return nil, fmt.Errorf("start feature container %s: %w", image, err)
	}

	featureJSON, err := runner.Run(ctx, tmpDir, nil, "docker", "cp", instance.ID+":/devcontainer-feature.json", "-")
	if err != nil {
		return nil, fmt.Errorf("extract devcontainer-feature.json from %s: %w", image, err)
	}

	installSh, err := runner.Run(ctx, tmpDir, nil, "docker", "cp", instance.ID+":/install.sh", "-")
	if err != nil {
		return nil, fmt.Errorf("extract install.sh from %s: %w", image, err)
	}

	feature, err := parseFeatureJSON(featureJSON)
	if err != nil {
		return nil, fmt.Errorf("parse feature metadata for %s: %w", image, err)
	}

	var scripts []FeatureScript
	if len(installSh) > 0 {
		scripts = append(scripts, FeatureScript{ID: featureID, Content: string(installSh)})
	}

	for _, dep := range feature.DependsOn {
		depRef := DevContainerFeatureRef{Source: dep, Version: feature.DependsOnVersion[dep]}
		depScripts, err := resolveOCIFeatureWithRunner(ctx, dep, depRef, engines, runner, cacheDir)
		if err != nil {
			return nil, fmt.Errorf("resolve dependency %s of %s: %w", dep, featureID, err)
		}
		scripts = append(scripts, depScripts...)
	}

	if err := os.MkdirAll(cachePath, 0o755); err == nil {
		_ = os.WriteFile(filepath.Join(cachePath, "devcontainer-feature.json"), featureJSON, 0o644)
		if len(installSh) > 0 {
			_ = os.WriteFile(filepath.Join(cachePath, "install.sh"), installSh, 0o755)
		}
	}

	return scripts, nil
}

type featureMetadata struct {
	ID             string
	Version        string
	Name           string
	DependsOn      []string
	DependsOnVersion map[string]string
}

func parseFeatureJSON(data []byte) (*featureMetadata, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	meta := &featureMetadata{
		DependsOn:        []string{},
		DependsOnVersion: map[string]string{},
	}
	if id, ok := raw["id"].(string); ok {
		meta.ID = id
	}
	if version, ok := raw["version"].(string); ok {
		meta.Version = version
	}
	if name, ok := raw["name"].(string); ok {
		meta.Name = name
	}
	if dependsOn, ok := raw["dependsOn"]; ok {
		switch v := dependsOn.(type) {
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok {
					meta.DependsOn = append(meta.DependsOn, s)
				}
			}
		case map[string]any:
			for key, val := range v {
				meta.DependsOn = append(meta.DependsOn, key)
				if opts, ok := val.(map[string]any); ok {
					if ver, ok := opts["version"].(string); ok {
						meta.DependsOnVersion[key] = ver
					}
				}
			}
		}
	}
	return meta, nil
}

func sanitizeImageRef(ref string) string {
	ref = strings.ReplaceAll(ref, "/", "_")
	ref = strings.ReplaceAll(ref, ":", "_")
	return ref
}

func pickEngine(engines *ContainerEngineRegistry) (ContainerEngine, bool) {
	if engines == nil {
		return nil, false
	}
	if e, ok := engines.Get(EngineDocker); ok {
		return e, true
	}
	if e, ok := engines.Get(EnginePodman); ok {
		return e, true
	}
	if e, ok := engines.Get(EngineAppleContainer); ok {
		return e, true
	}
	for _, e := range engines.List() {
		return e, true
	}
	return nil, false
}

func loadCachedFeature(cachePath string) ([]FeatureScript, error) {
	installPath := filepath.Join(cachePath, "install.sh")
	content, err := os.ReadFile(installPath)
	if err != nil {
		return nil, err
	}
	return []FeatureScript{{ID: filepath.Base(cachePath), Content: string(content)}}, nil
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

// ResolveDevContainerApplicationSpecWithRunner resolves a devcontainer driver
// into an xallet ApplicationSpec. When engines/runner are provided, OCI
// devcontainer features (ghcr.io/devcontainers/features/*) are pulled and
// executed; without them only local .devcontainer/ features are resolved.
func ResolveDevContainerApplicationSpecWithRunner(workload Manifest, driver *Driver, engines *ContainerEngineRegistry, runner Runner) (ApplicationSpec, error) {
	if driver == nil || driver.DevContainer == nil {
		return ApplicationSpec{}, errors.New("devcontainer spec is nil")
	}

	dc := driver.DevContainer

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

	cacheDir := ".devcontainer-cache"
	if r, ok := runner.(interface{ Root() string }); ok {
		cacheDir = filepath.Join(r.Root(), ".devcontainer-cache")
	}

	postCreateCommands := []string{}
	for featureID, ref := range dc.Features {
		var scripts []FeatureScript
		var err error
		if engines != nil && runner != nil {
			scripts, err = resolveOCIFeatureWithRunner(context.TODO(), featureID, ref, engines, runner, cacheDir)
		} else {
			scripts, err = resolveFeatureScripts(featureID, ref)
		}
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
