package runtime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

var displayInteractionHandlePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,127}$`)

const (
	defaultEngineProviderCapability  = "interaction.engine.provider.oci"
	engineProviderEndpointCapability = "interaction.engine.provider"
	engineProviderBearerPurpose      = "interaction.engine.provider.bearer"
	defaultDisplayTargetCapability   = "display.target.oci"
	displayTargetSurfacePrefix       = "display.surface.consume."
	defaultVNCGatewayTokenEnv        = "XALLET_VNC_GATEWAY_TOKEN"
)

type OCIDisplaySessionSpec struct {
	ID                 string                   `json:"id"`
	Surface            display.SurfaceSpec      `json:"surface"`
	ProviderWorkload   string                   `json:"providerWorkload,omitempty"`
	ProviderCapability string                   `json:"providerCapability,omitempty"`
	TargetWorkload     string                   `json:"targetWorkload,omitempty"`
	TargetCapability   string                   `json:"targetCapability,omitempty"`
	Engine             DisplayEngineSpec        `json:"engine"`
	Target             DisplayInteractionTarget `json:"target"`
	TargetVolumes      []VolumeSpec             `json:"targetVolumes,omitempty"`
	// Deprecated: interaction providers do not own target endpoints or volumes.
	EngineEndpoints map[string]EndpointSpec `json:"engineEndpoints,omitempty"`
	// Deprecated: use targetVolumes on the Xallet-owned target workload.
	EngineVolumes           []VolumeSpec `json:"engineVolumes,omitempty"`
	ProviderPort            int          `json:"providerPort,omitempty"`
	GatewayPort             int          `json:"gatewayPort,omitempty"`
	GatewayTokenEnvironment string       `json:"gatewayTokenEnvironment,omitempty"`
	ContainerEngine         EngineID     `json:"containerEngine,omitempty"`
}

type OCIDisplaySession struct {
	ID               string                               `json:"id"`
	ApplicationID    string                               `json:"applicationId"`
	Status           ApplicationStatus                    `json:"status"`
	ProviderWorkload string                               `json:"providerWorkload"`
	TargetWorkload   string                               `json:"targetWorkload"`
	ProviderBaseURL  string                               `json:"providerBaseUrl"`
	Surface          display.Surface                      `json:"surface"`
	Target           DisplayInteractionTarget             `json:"target"`
	Interaction      *DisplayEngineInstance               `json:"interaction,omitempty"`
	Observations     map[string]DisplaySessionObservation `json:"observations,omitempty"`
}

type OCIDisplaySessionRuntime struct {
	Spec                     OCIDisplaySessionSpec `json:"spec"`
	ProviderWorkload         string                `json:"providerWorkload"`
	TargetWorkload           string                `json:"targetWorkload"`
	ProviderBaseURL          string                `json:"providerBaseUrl"`
	ProviderTokenEnvironment string                `json:"providerTokenEnvironment"`
	InteractionInstanceID    string                `json:"interactionInstanceId"`
}

type DisplaySessionObservation struct {
	Status     string    `json:"status"`
	Healthy    bool      `json:"healthy"`
	ObservedAt time.Time `json:"observedAt"`
	Reason     string    `json:"reason,omitempty"`
}

func (s OCIDisplaySessionSpec) withDefaults() OCIDisplaySessionSpec {
	if s.Surface.Placement == "" {
		s.Surface.Placement = display.SurfaceOCIX11
	}
	s.Surface.ID = s.ID + "-surface"
	s.Surface = s.Surface.WithDefaults()
	if s.ProviderCapability == "" {
		s.ProviderCapability = defaultEngineProviderCapability
	}
	if s.TargetCapability == "" {
		s.TargetCapability = defaultDisplayTargetCapability
	}
	if s.Surface.Placement == display.SurfaceOCIX11 && s.GatewayPort == 0 {
		s.GatewayPort = 6080
	}
	if s.Surface.Placement == display.SurfaceOCIX11 && s.GatewayTokenEnvironment == "" {
		s.GatewayTokenEnvironment = defaultVNCGatewayTokenEnv
	}
	return s
}

func (s OCIDisplaySessionSpec) validate() error {
	s = s.withDefaults()
	if !applicationNamePattern.MatchString(s.ID) {
		return errors.New("display session id must match ^[a-z0-9][a-z0-9.-]*$")
	}
	if len(displayInteractionInstanceID(s.ID)) > 63 {
		return errors.New("display session id is too long for the interaction provider")
	}
	if err := s.Surface.Validate(); err != nil {
		return err
	}
	if s.Surface.Placement != display.SurfaceOCIX11 &&
		s.Surface.Placement != display.SurfaceOCIWayland {
		return errors.New("OCI display sessions require oci-x11 or oci-wayland surface placement")
	}
	if strings.TrimSpace(s.ProviderWorkload) == "" &&
		strings.TrimSpace(s.ProviderCapability) == "" {
		return errors.New("display engine provider workload or capability is required")
	}
	if strings.TrimSpace(s.Engine.Adapter) == "" {
		return errors.New("display engine adapter is required")
	}
	if strings.TrimSpace(s.Target.Kind) == "" {
		return errors.New("display interaction target kind is required")
	}
	if strings.TrimSpace(s.TargetWorkload) == "" &&
		strings.TrimSpace(s.TargetCapability) == "" {
		return errors.New("display target workload or capability is required")
	}
	if len(s.EngineEndpoints) > 0 {
		return errors.New("engineEndpoints is obsolete; declare endpoints on target and its workload")
	}
	if len(s.EngineVolumes) > 0 {
		return errors.New("engineVolumes is obsolete; use targetVolumes")
	}
	if s.ProviderPort < 0 || s.ProviderPort > 65535 {
		return errors.New("display session ports must be between 1 and 65535")
	}
	usesVNCGateway := s.Surface.Placement == display.SurfaceOCIX11
	if usesVNCGateway && (s.GatewayPort < 1 || s.GatewayPort > 65535) {
		return errors.New("display session gateway port must be between 1 and 65535")
	}
	if !usesVNCGateway && s.GatewayPort != 0 {
		return errors.New("VNC gateway is unavailable for oci-wayland surfaces")
	}
	if !usesVNCGateway && strings.TrimSpace(s.GatewayTokenEnvironment) != "" {
		return errors.New("VNC gateway token is unavailable for oci-wayland surfaces")
	}
	if usesVNCGateway && s.ProviderPort > 0 && s.ProviderPort == s.GatewayPort {
		return errors.New("display session published ports must be unique")
	}
	if usesVNCGateway && strings.TrimSpace(s.GatewayTokenEnvironment) == "" {
		return errors.New("VNC gateway token environment is required")
	}
	if s.Surface.Placement == display.SurfaceOCIWayland {
		for _, volume := range s.TargetVolumes {
			if volume.Target == s.Surface.RuntimeDirectory {
				return fmt.Errorf(
					"target volume target %s is reserved for the Wayland runtime",
					s.Surface.RuntimeDirectory,
				)
			}
		}
	}
	return nil
}

type displayEngineProviderWorkload struct {
	Manifest              Manifest
	Driver                Driver
	EndpointName          string
	Endpoint              EndpointSpec
	CredentialEnvironment string
}

type displayTargetWorkload struct {
	Manifest Manifest
	Driver   Driver
}

func resolveDisplayEngineProviderWorkload(
	catalog Catalog,
	spec OCIDisplaySessionSpec,
) (displayEngineProviderWorkload, error) {
	if serviceID := strings.TrimSpace(spec.ProviderWorkload); serviceID != "" {
		manifest, ok := catalog.GetByServiceID(serviceID)
		if !ok {
			return displayEngineProviderWorkload{}, fmt.Errorf(
				"display engine provider workload %q was not found",
				serviceID,
			)
		}
		return describeDisplayEngineProviderWorkload(manifest)
	}
	capability := strings.TrimSpace(spec.withDefaults().ProviderCapability)
	matches := []Manifest{}
	for _, manifest := range catalog.List() {
		if slices.Contains(manifest.Capabilities, capability) {
			matches = append(matches, manifest)
		}
	}
	if len(matches) == 0 {
		return displayEngineProviderWorkload{}, fmt.Errorf(
			"no display engine provider workload advertises capability %q",
			capability,
		)
	}
	if len(matches) > 1 {
		return displayEngineProviderWorkload{}, fmt.Errorf(
			"multiple display engine provider workloads advertise capability %q; select providerWorkload",
			capability,
		)
	}
	return describeDisplayEngineProviderWorkload(matches[0])
}

func describeDisplayEngineProviderWorkload(
	manifest Manifest,
) (displayEngineProviderWorkload, error) {
	target, ok := manifest.Hosts[HostDesktop]
	if !ok || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverOCI {
		return displayEngineProviderWorkload{}, fmt.Errorf(
			"display engine provider workload %q does not define an enabled desktop OCI runner",
			manifest.ServiceID,
		)
	}
	driver := *target.Driver
	endpointName := ""
	endpoint := EndpointSpec{}
	for name, candidate := range driver.Endpoints {
		if candidate.Capability != engineProviderEndpointCapability {
			continue
		}
		if endpointName != "" {
			return displayEngineProviderWorkload{}, fmt.Errorf(
				"display engine provider workload %q declares multiple provider endpoints",
				manifest.ServiceID,
			)
		}
		endpointName, endpoint = name, candidate
	}
	if endpointName == "" || endpoint.Protocol != "http" {
		return displayEngineProviderWorkload{}, fmt.Errorf(
			"display engine provider workload %q requires one HTTP endpoint with capability %q",
			manifest.ServiceID,
			engineProviderEndpointCapability,
		)
	}
	credentialEnvironment := ""
	for _, reference := range driver.Secrets {
		if reference.Purpose != engineProviderBearerPurpose {
			continue
		}
		if credentialEnvironment != "" {
			return displayEngineProviderWorkload{}, fmt.Errorf(
				"display engine provider workload %q declares multiple bearer credentials",
				manifest.ServiceID,
			)
		}
		credentialEnvironment = reference.Environment
	}
	if strings.TrimSpace(credentialEnvironment) == "" {
		return displayEngineProviderWorkload{}, fmt.Errorf(
			"display engine provider workload %q requires an environment-backed secret with purpose %q",
			manifest.ServiceID,
			engineProviderBearerPurpose,
		)
	}
	return displayEngineProviderWorkload{
		Manifest: manifest, Driver: driver,
		EndpointName: endpointName, Endpoint: endpoint,
		CredentialEnvironment: credentialEnvironment,
	}, nil
}

func resolveDisplayTargetWorkload(
	catalog Catalog,
	spec OCIDisplaySessionSpec,
) (displayTargetWorkload, error) {
	if serviceID := strings.TrimSpace(spec.TargetWorkload); serviceID != "" {
		manifest, ok := catalog.GetByServiceID(serviceID)
		if !ok {
			return displayTargetWorkload{}, fmt.Errorf(
				"display target workload %q was not found",
				serviceID,
			)
		}
		return describeDisplayTargetWorkload(manifest)
	}
	capability := strings.TrimSpace(spec.withDefaults().TargetCapability)
	matches := []Manifest{}
	for _, manifest := range catalog.List() {
		if slices.Contains(manifest.Capabilities, capability) {
			matches = append(matches, manifest)
		}
	}
	if len(matches) == 0 {
		return displayTargetWorkload{}, fmt.Errorf(
			"no display target workload advertises capability %q",
			capability,
		)
	}
	if len(matches) > 1 {
		return displayTargetWorkload{}, fmt.Errorf(
			"multiple display target workloads advertise capability %q; select targetWorkload",
			capability,
		)
	}
	return describeDisplayTargetWorkload(matches[0])
}

func describeDisplayTargetWorkload(manifest Manifest) (displayTargetWorkload, error) {
	target, ok := manifest.Hosts[HostDesktop]
	if !ok || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverOCI {
		return displayTargetWorkload{}, fmt.Errorf(
			"display target workload %q does not define an enabled desktop OCI runner",
			manifest.ServiceID,
		)
	}
	return displayTargetWorkload{Manifest: manifest, Driver: *target.Driver}, nil
}

func BuildOCIDisplaySessionApplication(
	spec OCIDisplaySessionSpec,
	providerManifest Manifest,
	targetManifests ...Manifest,
) (ApplicationSpec, error) {
	spec = spec.withDefaults()
	if err := spec.validate(); err != nil {
		return ApplicationSpec{}, err
	}
	provider, err := describeDisplayEngineProviderWorkload(providerManifest)
	if err != nil {
		return ApplicationSpec{}, err
	}
	if len(targetManifests) != 1 {
		return ApplicationSpec{}, errors.New("display session application requires exactly one target workload")
	}
	target, err := describeDisplayTargetWorkload(targetManifests[0])
	if err != nil {
		return ApplicationSpec{}, err
	}
	return buildOCIDisplaySessionApplication(spec, provider, target)
}

func buildOCIDisplaySessionApplication(
	spec OCIDisplaySessionSpec,
	provider displayEngineProviderWorkload,
	target displayTargetWorkload,
) (ApplicationSpec, error) {
	if err := validateDisplayTargetSurfaceCapability(
		target.Manifest,
		spec.Surface.Backend(),
	); err != nil {
		return ApplicationSpec{}, err
	}
	sessionEngine := spec.ContainerEngine
	if sessionEngine == "" {
		providerEngine := provider.Driver.Engine.Pin
		targetEngine := target.Driver.Engine.Pin
		if providerEngine != "" && targetEngine != "" && providerEngine != targetEngine {
			return ApplicationSpec{}, fmt.Errorf(
				"display provider engine %s conflicts with target engine %s; select compatible workloads",
				providerEngine,
				targetEngine,
			)
		}
		sessionEngine = providerEngine
		if sessionEngine == "" {
			sessionEngine = targetEngine
		}
	}
	if sessionEngine == "" {
		return ApplicationSpec{}, errors.New(
			"display session requires containerEngine or a provider or target workload pinned to one OCI engine",
		)
	}
	placement := EnginePlacement{Pin: sessionEngine}
	providerEndpoints := cloneEndpointSpecs(provider.Driver.Endpoints)
	providerEndpoint := providerEndpoints[provider.EndpointName]
	if spec.ProviderPort > 0 {
		providerEndpoint.Published = spec.ProviderPort
	}
	if providerEndpoint.Published == 0 {
		return ApplicationSpec{}, errors.New("display engine provider endpoint requires a published port")
	}
	if spec.Surface.Placement == display.SurfaceOCIX11 &&
		providerEndpoint.Published == spec.GatewayPort {
		return ApplicationSpec{}, errors.New("display engine provider and gateway published ports must be unique")
	}
	providerEndpoint.Visibility = "private"
	providerEndpoints[provider.EndpointName] = providerEndpoint
	providerPlacement := EnginePlacement{
		Pin:     sessionEngine,
		Require: append([]string(nil), provider.Driver.Engine.Require...),
	}
	surfaceService, surface := buildOCIDisplaySessionSurface(spec, placement)
	targetService, err := buildOCIDisplaySessionTarget(
		spec,
		target,
		surfaceService,
		surface,
		sessionEngine,
	)
	if err != nil {
		return ApplicationSpec{}, err
	}
	services := map[string]ApplicationService{
		"surface": surfaceService,
		"target":  targetService,
		"engine-provider": {
			Image:       provider.Driver.Image,
			Build:       cloneImageBuildSpec(provider.Driver.Build),
			PullPolicy:  provider.Driver.PullPolicy,
			Platform:    provider.Driver.Platform,
			Command:     append([]string(nil), provider.Driver.Args...),
			Environment: cloneStringMap(provider.Driver.Environment),
			Volumes:     append([]VolumeSpec(nil), provider.Driver.Volumes...),
			Secrets:     cloneSecretReferences(provider.Driver.Secrets),
			Networks:    []string{"display", "ingress"},
			DependsOn: map[string]Dependency{
				"target": {Condition: "service_healthy"},
			},
			Resources:  provider.Driver.Resources,
			Devices:    append([]DeviceSpec(nil), provider.Driver.Devices...),
			Health:     cloneContainerHealthSpec(provider.Driver.ContainerHealth),
			User:       provider.Driver.User,
			WorkingDir: provider.Driver.WorkingDir,
			ReadOnly:   provider.Driver.ReadOnly,
			Replicas:   provider.Driver.Replicas,
			Extension: ApplicationServiceExtension{
				Engine:    providerPlacement,
				Endpoints: providerEndpoints,
			},
		},
	}
	if spec.Surface.Placement == display.SurfaceOCIX11 {
		services["vnc-gateway"] = buildOCIDisplaySessionVNCGateway(spec, placement)
	}
	return ApplicationSpec{
		Name: "display-session-" + spec.ID,
		Networks: map[string]NetworkSpec{
			"display": {Internal: true},
			"ingress": {},
		},
		Services: services,
	}, nil
}

func validateDisplayTargetSurfaceCapability(
	manifest Manifest,
	backend display.SurfaceBackend,
) error {
	required := displayTargetSurfacePrefix + string(backend)
	for _, capability := range manifest.Capabilities {
		if capability == required {
			return nil
		}
	}
	return fmt.Errorf(
		"display target workload %q does not advertise capability %q",
		manifest.ServiceID,
		required,
	)
}

func buildOCIDisplaySessionTarget(
	spec OCIDisplaySessionSpec,
	target displayTargetWorkload,
	surfaceService ApplicationService,
	surface display.Surface,
	sessionEngine EngineID,
) (ApplicationService, error) {
	if target.Driver.Replicas > 1 {
		return ApplicationService{}, errors.New("display target workload must use exactly one replica")
	}
	endpoints := cloneEndpointSpecs(target.Driver.Endpoints)
	for name, endpoint := range endpoints {
		endpoint.Published = 0
		endpoint.Visibility = "application"
		endpoints[name] = endpoint
	}
	if err := validateDisplayInteractionTarget(spec.Target, endpoints); err != nil {
		return ApplicationService{}, err
	}
	environment := cloneStringMap(target.Driver.Environment)
	for key, value := range surface.Environment {
		environment[key] = value
	}
	volumes := append([]VolumeSpec(nil), target.Driver.Volumes...)
	volumes = append(volumes, spec.TargetVolumes...)
	if spec.Surface.Placement == display.SurfaceOCIWayland {
		var err error
		volumes, err = attachDisplaySurfaceVolume(volumes, surfaceService.Volumes[0])
		if err != nil {
			return ApplicationService{}, err
		}
	}
	return ApplicationService{
		Image:       target.Driver.Image,
		Build:       cloneImageBuildSpec(target.Driver.Build),
		PullPolicy:  target.Driver.PullPolicy,
		Platform:    target.Driver.Platform,
		Command:     append([]string(nil), target.Driver.Args...),
		Environment: environment,
		Volumes:     volumes,
		Secrets:     cloneSecretReferences(target.Driver.Secrets),
		Networks:    []string{"display", "ingress"},
		DependsOn: map[string]Dependency{
			"surface": {Condition: "service_healthy"},
		},
		Resources:  target.Driver.Resources,
		Devices:    append([]DeviceSpec(nil), target.Driver.Devices...),
		Health:     cloneContainerHealthSpec(target.Driver.ContainerHealth),
		User:       target.Driver.User,
		WorkingDir: target.Driver.WorkingDir,
		ReadOnly:   target.Driver.ReadOnly,
		Replicas:   target.Driver.Replicas,
		Extension: ApplicationServiceExtension{
			Engine: EnginePlacement{
				Pin:     sessionEngine,
				Require: append([]string(nil), target.Driver.Engine.Require...),
			},
			Endpoints: endpoints,
		},
	}, nil
}

func validateDisplayInteractionTarget(
	target DisplayInteractionTarget,
	declared map[string]EndpointSpec,
) error {
	seen := map[string]bool{}
	for _, endpoint := range target.Endpoints {
		if !displayInteractionHandlePattern.MatchString(endpoint.Name) ||
			strings.TrimSpace(endpoint.Protocol) == "" {
			return errors.New("display target endpoint name and protocol are required")
		}
		if seen[endpoint.Name] {
			return fmt.Errorf("display target endpoint %q is duplicated", endpoint.Name)
		}
		seen[endpoint.Name] = true
		declaration, ok := declared[endpoint.Name]
		if !ok {
			return fmt.Errorf(
				"display target endpoint %q is not declared by the target workload",
				endpoint.Name,
			)
		}
		parsed, err := url.Parse(endpoint.URL)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return fmt.Errorf("display target endpoint %q URL is invalid", endpoint.Name)
		}
		if parsed.User != nil {
			return fmt.Errorf("display target endpoint %q URL must not contain credentials", endpoint.Name)
		}
		if parsed.Hostname() != "target" {
			return fmt.Errorf(
				"display target endpoint %q must use the application service hostname target",
				endpoint.Name,
			)
		}
		port := parsed.Port()
		if port == "" {
			switch parsed.Scheme {
			case "http", "ws":
				port = "80"
			case "https", "wss":
				port = "443"
			default:
				return fmt.Errorf("display target endpoint %q URL requires a port", endpoint.Name)
			}
		}
		value, err := strconv.Atoi(port)
		if err != nil || value != declaration.Target {
			return fmt.Errorf(
				"display target endpoint %q URL port must match workload target port %d",
				endpoint.Name,
				declaration.Target,
			)
		}
	}
	for name, value := range target.Handles {
		if !displayInteractionHandlePattern.MatchString(name) || value == "" ||
			strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("display target handle %q is invalid", name)
		}
	}
	return nil
}

func buildOCIDisplaySessionSurface(
	spec OCIDisplaySessionSpec,
	placement EnginePlacement,
) (ApplicationService, display.Surface) {
	surface := display.Surface{
		ID: spec.Surface.ID, Placement: spec.Surface.Placement,
		Backend: spec.Surface.Backend(), WorkloadID: "display-session-" + spec.ID,
		Monitors: append([]display.Monitor(nil), spec.Surface.Monitors...),
	}
	if spec.Surface.Placement == display.SurfaceOCIWayland {
		runtimeVolume := displaySurfaceWorkloadID(spec.Surface.ID) + "-wayland-runtime"
		runtimeMount := VolumeSpec{
			Source: runtimeVolume, Target: spec.Surface.RuntimeDirectory,
			Type: "named", Lifecycle: "application",
		}
		surface.Environment = map[string]string{
			"WAYLAND_DISPLAY": spec.Surface.WaylandDisplay,
			"XDG_RUNTIME_DIR": spec.Surface.RuntimeDirectory,
		}
		surface.Handles = map[string]string{
			"wayland.runtime.volume":    runtimeVolume,
			"wayland.runtime.directory": spec.Surface.RuntimeDirectory,
			"wayland.socket":            spec.Surface.WaylandDisplay,
		}
		surface.Capabilities = []string{
			"display.surface", "display.surface.wayland", "display.acceleration.software",
			"display.handle.wayland-socket-volume",
		}
		return ApplicationService{
			Image: spec.Surface.OCIImage,
			Build: &ImageBuildSpec{Context: "infra/display/wayland", File: "Containerfile"},
			Environment: map[string]string{
				"WAYLAND_DISPLAY": spec.Surface.WaylandDisplay,
				"XDG_RUNTIME_DIR": spec.Surface.RuntimeDirectory,
				"SURFACE_WIDTH":   strconv.Itoa(spec.Surface.Width),
				"SURFACE_HEIGHT":  strconv.Itoa(spec.Surface.Height),
			},
			Volumes:  []VolumeSpec{runtimeMount},
			Networks: []string{"display"},
			Health: &ContainerHealthSpec{
				Command:         []string{"wayland-info"},
				IntervalSeconds: 5, TimeoutSeconds: 3, Retries: 10,
			},
			Extension: ApplicationServiceExtension{Engine: placement},
		}, surface
	}

	displayValue := "surface:" + strconv.Itoa(spec.Surface.DisplayNumber)
	geometry := fmt.Sprintf(
		"%dx%dx%d",
		spec.Surface.Width,
		spec.Surface.Height,
		spec.Surface.Depth,
	)
	surface.Environment = map[string]string{"DISPLAY": displayValue}
	surface.Endpoints = []display.Endpoint{{
		Name: "vnc-websocket", Protocol: "vnc.websocket",
		URL:        fmt.Sprintf("ws://127.0.0.1:%d/v1/vnc", spec.GatewayPort),
		Visibility: "private",
	}}
	surface.Capabilities = []string{
		"display.surface", "display.surface.x11", "display.acceleration.software",
		"display.transport.vnc.websocket.authenticated",
	}
	return ApplicationService{
		Image: spec.Surface.OCIImage,
		Build: &ImageBuildSpec{Context: "infra/display/x11", File: "Containerfile"},
		Environment: map[string]string{
			"DISPLAY_NUMBER": strconv.Itoa(spec.Surface.DisplayNumber),
			"GEOMETRY":       geometry,
			"VNC_PORT":       strconv.Itoa(5900 + spec.Surface.DisplayNumber),
		},
		Networks: []string{"display"},
		Health: &ContainerHealthSpec{
			Command:         []string{"xdpyinfo", "-display", ":" + strconv.Itoa(spec.Surface.DisplayNumber)},
			IntervalSeconds: 5, TimeoutSeconds: 3, Retries: 10,
		},
		Extension: ApplicationServiceExtension{
			Engine: placement,
			Endpoints: map[string]EndpointSpec{
				"x11": {Target: 6000 + spec.Surface.DisplayNumber, Protocol: "tcp", Visibility: "application"},
				"vnc": {Target: 5900 + spec.Surface.DisplayNumber, Protocol: "tcp", Visibility: "application"},
			},
		},
	}, surface
}

func buildOCIDisplaySessionVNCGateway(
	spec OCIDisplaySessionSpec,
	placement EnginePlacement,
) ApplicationService {
	return ApplicationService{
		Image: "xallet/vnc-gateway:local",
		Build: &ImageBuildSpec{
			Context: ".",
			File:    "infra/display/vnc-gateway/Containerfile",
		},
		Environment: map[string]string{
			"XALLET_VNC_GATEWAY_BIND": "0.0.0.0:6080",
			"XALLET_VNC_UPSTREAM":     "surface:" + strconv.Itoa(5900+spec.Surface.DisplayNumber),
		},
		Secrets: map[string]SecretReference{
			"XALLET_VNC_GATEWAY_TOKEN": {
				Environment: spec.GatewayTokenEnvironment,
				Required:    true,
			},
		},
		Networks: []string{"display", "ingress"},
		DependsOn: map[string]Dependency{
			"surface": {Condition: "service_healthy"},
		},
		Extension: ApplicationServiceExtension{
			Engine: placement,
			Endpoints: map[string]EndpointSpec{
				"vnc-websocket": {
					Capability: "display.vnc.connect",
					Target:     6080, Published: spec.GatewayPort,
					Protocol: "ws", Visibility: "private",
				},
			},
		},
	}
}

func attachDisplaySurfaceVolume(
	volumes []VolumeSpec,
	surface VolumeSpec,
) ([]VolumeSpec, error) {
	for _, volume := range volumes {
		if volume.Target != surface.Target {
			continue
		}
		if volume == surface {
			return volumes, nil
		}
		return nil, fmt.Errorf(
			"display target volume target %s conflicts with the surface runtime",
			surface.Target,
		)
	}
	return append(volumes, surface), nil
}

func (s *Server) startOCIDisplaySession(
	ctx context.Context,
	spec OCIDisplaySessionSpec,
) (OCIDisplaySession, error) {
	spec = spec.withDefaults()
	provider, err := resolveDisplayEngineProviderWorkload(s.catalog, spec)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	target, err := resolveDisplayTargetWorkload(s.catalog, spec)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	providerPort := provider.Endpoint.Published
	if spec.ProviderPort > 0 {
		providerPort = spec.ProviderPort
	}
	providerToken := os.Getenv(provider.CredentialEnvironment)
	if providerToken == "" {
		return OCIDisplaySession{}, fmt.Errorf(
			"display provider token environment %s is not set",
			provider.CredentialEnvironment,
		)
	}
	if spec.Surface.Placement == display.SurfaceOCIX11 &&
		os.Getenv(spec.GatewayTokenEnvironment) == "" {
		return OCIDisplaySession{}, fmt.Errorf(
			"VNC gateway token environment %s is not set",
			spec.GatewayTokenEnvironment,
		)
	}
	application, err := buildOCIDisplaySessionApplication(spec, provider, target)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	inventories := s.engines.List()
	if len(inventories) == 0 {
		inventories = s.engines.ProbeAll(ctx)
	}
	plan, err := s.planner.Plan(application, inventories)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	if _, err := s.store.SaveApplication(application, plan); err != nil {
		return OCIDisplaySession{}, err
	}
	if _, err := s.store.SetApplicationDisplaySession(application.Name, OCIDisplaySessionRuntime{
		Spec:                     spec,
		ProviderWorkload:         provider.Manifest.ServiceID,
		TargetWorkload:           target.Manifest.ServiceID,
		ProviderBaseURL:          fmt.Sprintf("http://127.0.0.1:%d", providerPort),
		ProviderTokenEnvironment: provider.CredentialEnvironment,
		InteractionInstanceID:    displayInteractionInstanceID(spec.ID),
	}); err != nil {
		return OCIDisplaySession{}, err
	}
	if _, err := s.store.SetApplicationDesired(application.Name, ApplicationRunning); err != nil {
		return OCIDisplaySession{}, err
	}
	record, err := s.applicationController.Up(ctx, application.Name)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	_, sessionSurface := buildOCIDisplaySessionSurface(spec, EnginePlacement{})
	session := OCIDisplaySession{
		ID: spec.ID, ApplicationID: application.Name, Status: record.Status,
		ProviderWorkload: provider.Manifest.ServiceID,
		TargetWorkload:   target.Manifest.ServiceID,
		ProviderBaseURL:  fmt.Sprintf("http://127.0.0.1:%d", providerPort),
		Surface:          sessionSurface,
		Target:           spec.Target,
	}
	providerCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := waitForDisplayProvider(providerCtx, session.ProviderBaseURL); err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("wait for display engine provider: %w", err)
	}
	interaction, err := connectOCIDisplaySessionEngine(
		providerCtx,
		spec,
		session.ProviderBaseURL,
		providerToken,
	)
	if err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("connect interaction engine: %w", err)
	}
	session.Interaction = &interaction
	if observed, observeErr := s.applicationController.Observe(ctx, application.Name); observeErr == nil {
		record = observed
	}
	session.Observations = displaySessionObservations(record, &interaction, time.Now().UTC())
	return session, nil
}

func (s *Server) stopOCIDisplaySession(
	ctx context.Context,
	id string,
) error {
	applicationID := "display-session-" + id
	record, getErr := s.store.GetApplication(applicationID)
	if getErr != nil {
		return getErr
	}
	if _, err := s.store.SetApplicationDesired(applicationID, ApplicationStopped); err != nil {
		return err
	}
	disconnectErr := s.disconnectOCIDisplaySession(ctx, record)
	_, downErr := s.applicationController.Down(ctx, applicationID)
	return errors.Join(disconnectErr, downErr)
}

func (s *Server) disconnectOCIDisplaySession(ctx context.Context, record ApplicationRecord) error {
	runtimeSpec := record.DisplaySession
	if runtimeSpec == nil {
		return nil
	}
	token := os.Getenv(runtimeSpec.ProviderTokenEnvironment)
	if token == "" {
		return fmt.Errorf("display provider token environment %s is not set", runtimeSpec.ProviderTokenEnvironment)
	}
	client, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
		BaseURL: runtimeSpec.ProviderBaseURL, Token: token, HTTPClient: s.displayProviderHTTPClient,
	})
	if err != nil {
		return err
	}
	disconnectContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := client.Disconnect(disconnectContext, runtimeSpec.InteractionInstanceID); err != nil {
		var providerErr *DisplayEngineProviderHTTPError
		if errors.As(err, &providerErr) && providerErr.StatusCode == 404 {
			return nil
		}
		return fmt.Errorf("disconnect interaction provider: %w", err)
	}
	return nil
}

func (s *Server) observeOCIDisplaySession(ctx context.Context, id string) (OCIDisplaySession, error) {
	record, err := s.store.GetApplication("display-session-" + id)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	runtimeSpec := record.DisplaySession
	if runtimeSpec == nil {
		return OCIDisplaySession{}, errors.New("application is not an OCI display session")
	}
	record, observeErr := s.applicationController.Observe(ctx, record.ID)
	_, surface := buildOCIDisplaySessionSurface(runtimeSpec.Spec, EnginePlacement{})
	session := OCIDisplaySession{
		ID: id, ApplicationID: record.ID, Status: record.Status,
		ProviderWorkload: runtimeSpec.ProviderWorkload,
		TargetWorkload:   runtimeSpec.TargetWorkload,
		ProviderBaseURL:  runtimeSpec.ProviderBaseURL,
		Surface:          surface, Target: runtimeSpec.Spec.Target,
	}
	var interaction *DisplayEngineInstance
	providerObservationError := ""
	if token := os.Getenv(runtimeSpec.ProviderTokenEnvironment); token != "" {
		client, clientErr := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
			BaseURL: runtimeSpec.ProviderBaseURL, Token: token, HTTPClient: s.displayProviderHTTPClient,
		})
		if clientErr == nil {
			if value, instanceErr := client.Instance(ctx, runtimeSpec.InteractionInstanceID); instanceErr == nil {
				interaction = &value
				session.Interaction = interaction
			} else {
				providerObservationError = instanceErr.Error()
			}
		} else {
			providerObservationError = clientErr.Error()
		}
	} else {
		providerObservationError = "provider token environment is not set"
	}
	session.Observations = displaySessionObservations(record, interaction, time.Now().UTC())
	if providerObservationError != "" {
		providerObservation := session.Observations["provider"]
		providerObservation.Reason = providerObservationError
		session.Observations["provider"] = providerObservation
	}
	return session, observeErr
}

func displaySessionObservations(record ApplicationRecord, interaction *DisplayEngineInstance, now time.Time) map[string]DisplaySessionObservation {
	observations := map[string]DisplaySessionObservation{}
	for _, role := range []string{"surface", "target", "engine-provider"} {
		observation := DisplaySessionObservation{Status: "missing", ObservedAt: now, Reason: "service instance is missing"}
		for _, instance := range record.Instances {
			if instance.ServiceID != role {
				continue
			}
			observation.Status = string(instance.Status)
			observation.Healthy = instance.Status == InstanceRunning && (record.Spec.Services[role].Health == nil || instance.Healthy)
			observation.ObservedAt = instance.ObservedAt
			if observation.ObservedAt.IsZero() {
				observation.ObservedAt = instance.UpdatedAt
			}
			observation.Reason = instance.LastError
			break
		}
		observations[role] = observation
	}
	provider := observations["engine-provider"]
	if interaction == nil {
		provider.Healthy = false
		if provider.Reason == "" {
			provider.Reason = "interaction instance is unavailable"
		}
	} else {
		provider.Status = interaction.Health.Status
		provider.Healthy = interaction.Health.Status == "connected" || interaction.Health.Status == "healthy"
		provider.ObservedAt = interaction.Health.ObservedAt
		provider.Reason = interaction.Health.Message
	}
	observations["provider"] = provider
	delete(observations, "engine-provider")
	return observations
}

func (s *Server) ReconcileOCIDisplaySessions(ctx context.Context) []error {
	failures := []error{}
	for _, record := range s.store.ListApplications() {
		runtimeSpec := record.DisplaySession
		if runtimeSpec == nil {
			continue
		}
		if record.Desired == ApplicationStopped {
			if err := s.stopOCIDisplaySession(ctx, runtimeSpec.Spec.ID); err != nil {
				failures = append(failures, fmt.Errorf("reconcile display session %s stopped: %w", runtimeSpec.Spec.ID, err))
			}
			continue
		}
		observed, observeErr := s.applicationController.Observe(ctx, record.ID)
		if observeErr != nil || observed.Status != ApplicationRunning {
			_ = s.disconnectOCIDisplaySession(ctx, observed)
			if _, err := s.applicationController.Up(ctx, record.ID); err != nil {
				failures = append(failures, fmt.Errorf("reconcile display session %s application: %w", runtimeSpec.Spec.ID, err))
				continue
			}
		}
		token := os.Getenv(runtimeSpec.ProviderTokenEnvironment)
		client, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
			BaseURL: runtimeSpec.ProviderBaseURL, Token: token, HTTPClient: s.displayProviderHTTPClient,
		})
		if err != nil {
			failures = append(failures, fmt.Errorf("reconcile display session %s provider: %w", runtimeSpec.Spec.ID, err))
			continue
		}
		if interaction, err := client.Instance(ctx, runtimeSpec.InteractionInstanceID); err == nil {
			if interaction.Health.Status == "connected" || interaction.Health.Status == "healthy" {
				continue
			}
			_ = client.Disconnect(ctx, runtimeSpec.InteractionInstanceID)
		} else {
			var providerErr *DisplayEngineProviderHTTPError
			if !errors.As(err, &providerErr) || providerErr.StatusCode != 404 {
				failures = append(failures, fmt.Errorf("reconcile display session %s provider observation: %w", runtimeSpec.Spec.ID, err))
				continue
			}
		}
		providerCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		wait := s.displayProviderWait
		if wait == nil {
			wait = waitForDisplayProvider
		}
		if err := wait(providerCtx, runtimeSpec.ProviderBaseURL); err == nil {
			_, err = client.Connect(providerCtx, DisplayEngineConnectRequest{
				InstanceID: runtimeSpec.InteractionInstanceID,
				Engine:     runtimeSpec.Spec.Engine,
				Target:     runtimeSpec.Spec.Target,
			})
		}
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("reconcile display session %s connection: %w", runtimeSpec.Spec.ID, err))
		}
	}
	return failures
}

func connectOCIDisplaySessionEngine(
	ctx context.Context,
	spec OCIDisplaySessionSpec,
	providerBaseURL string,
	providerToken string,
) (DisplayEngineInstance, error) {
	spec = spec.withDefaults()
	client, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
		BaseURL: providerBaseURL,
		Token:   providerToken,
	})
	if err != nil {
		return DisplayEngineInstance{}, err
	}
	request := DisplayEngineConnectRequest{
		InstanceID: displayInteractionInstanceID(spec.ID),
		Engine:     spec.Engine,
		Target:     spec.Target,
	}
	return client.Connect(ctx, request)
}

func displayInteractionInstanceID(sessionID string) string {
	value := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(sessionID), ".", "-"))
	return "session-" + value
}

func waitForDisplayProvider(ctx context.Context, address string) error {
	deadline := time.NewTicker(100 * time.Millisecond)
	defer deadline.Stop()
	for {
		connection, err := net.DialTimeout("tcp", strings.TrimPrefix(address, "http://"), 200*time.Millisecond)
		if err == nil {
			_ = connection.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
		}
	}
}
