package runtime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

const (
	defaultEngineProviderCapability  = "display.engine.provider.oci"
	engineProviderEndpointCapability = "display.engine.provider"
	engineProviderBearerPurpose      = "display.engine.provider.bearer"
	engineProviderSurfacePrefix      = "display.surface.consume."
	defaultVNCGatewayTokenEnv        = "XALLET_VNC_GATEWAY_TOKEN"
)

type OCIDisplaySessionSpec struct {
	ID                      string                  `json:"id"`
	Surface                 display.SurfaceSpec     `json:"surface"`
	ProviderWorkload        string                  `json:"providerWorkload,omitempty"`
	ProviderCapability      string                  `json:"providerCapability,omitempty"`
	Engine                  DisplayEngineSpec       `json:"engine"`
	EngineEndpoints         map[string]EndpointSpec `json:"engineEndpoints,omitempty"`
	EngineVolumes           []VolumeSpec            `json:"engineVolumes,omitempty"`
	ProviderPort            int                     `json:"providerPort,omitempty"`
	GatewayPort             int                     `json:"gatewayPort,omitempty"`
	GatewayTokenEnvironment string                  `json:"gatewayTokenEnvironment,omitempty"`
	ContainerEngine         EngineID                `json:"containerEngine,omitempty"`
}

type OCIDisplaySession struct {
	ID               string                 `json:"id"`
	ApplicationID    string                 `json:"applicationId"`
	Status           ApplicationStatus      `json:"status"`
	ProviderWorkload string                 `json:"providerWorkload"`
	ProviderBaseURL  string                 `json:"providerBaseUrl"`
	Surface          display.Surface        `json:"surface"`
	Engine           *DisplayEngineInstance `json:"engine,omitempty"`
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
	publishedPorts := map[int]string{}
	if usesVNCGateway {
		publishedPorts[s.GatewayPort] = "vnc-websocket"
	}
	if s.ProviderPort > 0 {
		publishedPorts[s.ProviderPort] = "provider"
	}
	targetPorts := map[int]string{}
	for name, endpoint := range s.EngineEndpoints {
		if endpoint.Target < 1 || endpoint.Target > 65535 ||
			endpoint.Published < 1 || endpoint.Published > 65535 {
			return fmt.Errorf("engine endpoint %s ports must be between 1 and 65535", name)
		}
		if strings.TrimSpace(endpoint.Protocol) == "" {
			return fmt.Errorf("engine endpoint %s protocol is required", name)
		}
		if endpoint.Visibility != "" && endpoint.Visibility != "private" {
			return fmt.Errorf("engine endpoint %s must use private visibility", name)
		}
		if existing, exists := publishedPorts[endpoint.Published]; exists {
			return fmt.Errorf(
				"engine endpoint %s published port conflicts with %s",
				name,
				existing,
			)
		}
		if existing, exists := targetPorts[endpoint.Target]; exists {
			return fmt.Errorf(
				"engine endpoint %s target port conflicts with %s",
				name,
				existing,
			)
		}
		publishedPorts[endpoint.Published] = name
		targetPorts[endpoint.Target] = name
	}
	if usesVNCGateway && strings.TrimSpace(s.GatewayTokenEnvironment) == "" {
		return errors.New("VNC gateway token environment is required")
	}
	if s.Surface.Placement == display.SurfaceOCIWayland {
		for _, volume := range s.EngineVolumes {
			if volume.Target == s.Surface.RuntimeDirectory {
				return fmt.Errorf(
					"engine volume target %s is reserved for the Wayland runtime",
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

func BuildOCIDisplaySessionApplication(
	spec OCIDisplaySessionSpec,
	providerManifest Manifest,
) (ApplicationSpec, error) {
	spec = spec.withDefaults()
	if err := spec.validate(); err != nil {
		return ApplicationSpec{}, err
	}
	provider, err := describeDisplayEngineProviderWorkload(providerManifest)
	if err != nil {
		return ApplicationSpec{}, err
	}
	return buildOCIDisplaySessionApplication(spec, provider)
}

func buildOCIDisplaySessionApplication(
	spec OCIDisplaySessionSpec,
	provider displayEngineProviderWorkload,
) (ApplicationSpec, error) {
	if err := validateDisplayProviderSurfaceCapability(
		provider.Manifest,
		spec.Surface.Backend(),
	); err != nil {
		return ApplicationSpec{}, err
	}
	sessionEngine := spec.ContainerEngine
	if sessionEngine == "" {
		sessionEngine = provider.Driver.Engine.Pin
	}
	if sessionEngine == "" {
		return ApplicationSpec{}, errors.New(
			"display session requires containerEngine or a provider workload pinned to one OCI engine",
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
	for name, endpoint := range spec.EngineEndpoints {
		if name == provider.EndpointName {
			return ApplicationSpec{}, fmt.Errorf("engine endpoint name %q is reserved by the provider workload", name)
		}
		if endpoint.Visibility == "" {
			endpoint.Visibility = "private"
		}
		if endpoint.Published == providerEndpoint.Published {
			return ApplicationSpec{}, fmt.Errorf(
				"engine endpoint %s published port conflicts with provider workload",
				name,
			)
		}
		providerEndpoints[name] = endpoint
	}
	providerPlacement := EnginePlacement{
		Pin:     sessionEngine,
		Require: append([]string(nil), provider.Driver.Engine.Require...),
	}
	surfaceService, surface := buildOCIDisplaySessionSurface(spec, placement)
	providerEnvironment := cloneStringMap(provider.Driver.Environment)
	for key, value := range surface.Environment {
		providerEnvironment[key] = value
	}
	providerVolumes := append([]VolumeSpec(nil), provider.Driver.Volumes...)
	providerVolumes = append(providerVolumes, spec.EngineVolumes...)
	if spec.Surface.Placement == display.SurfaceOCIWayland {
		waylandVolume := surfaceService.Volumes[0]
		var err error
		providerVolumes, err = attachDisplaySurfaceVolume(providerVolumes, waylandVolume)
		if err != nil {
			return ApplicationSpec{}, err
		}
	}
	services := map[string]ApplicationService{
		"surface": surfaceService,
		"engine-provider": {
			Image:       provider.Driver.Image,
			Build:       cloneImageBuildSpec(provider.Driver.Build),
			PullPolicy:  provider.Driver.PullPolicy,
			Platform:    provider.Driver.Platform,
			Command:     append([]string(nil), provider.Driver.Args...),
			Environment: providerEnvironment,
			Volumes:     providerVolumes,
			Secrets:     cloneSecretReferences(provider.Driver.Secrets),
			Networks:    []string{"display", "ingress"},
			DependsOn: map[string]Dependency{
				"surface": {Condition: "service_healthy"},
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

func validateDisplayProviderSurfaceCapability(
	manifest Manifest,
	backend display.SurfaceBackend,
) error {
	required := engineProviderSurfacePrefix + string(backend)
	declaresSurfaceSupport := false
	for _, capability := range manifest.Capabilities {
		if strings.HasPrefix(capability, engineProviderSurfacePrefix) {
			declaresSurfaceSupport = true
		}
		if capability == required {
			return nil
		}
	}
	if backend == display.SurfaceBackendX11 && !declaresSurfaceSupport {
		return nil
	}
	return fmt.Errorf(
		"display engine provider workload %q does not advertise capability %q",
		manifest.ServiceID,
		required,
	)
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
			"display engine provider volume target %s conflicts with the surface runtime",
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
	application, err := buildOCIDisplaySessionApplication(spec, provider)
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
		ProviderBaseURL:  fmt.Sprintf("http://127.0.0.1:%d", providerPort),
		Surface:          sessionSurface,
	}
	providerCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := waitForDisplayProvider(providerCtx, session.ProviderBaseURL); err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("wait for display engine provider: %w", err)
	}
	engine, err := launchOCIDisplaySessionEngine(
		providerCtx,
		spec,
		session.ProviderBaseURL,
		providerToken,
	)
	if err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("launch display engine: %w", err)
	}
	session.Engine = &engine
	return session, nil
}

func (s *Server) stopOCIDisplaySession(
	ctx context.Context,
	id string,
) error {
	applicationID := "display-session-" + id
	if _, err := s.store.SetApplicationDesired(applicationID, ApplicationStopped); err != nil {
		return err
	}
	_, err := s.applicationController.Down(ctx, applicationID)
	return err
}

func launchOCIDisplaySessionEngine(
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
	_, surface := buildOCIDisplaySessionSurface(spec, EnginePlacement{})
	request := DisplayEngineLaunchRequest{
		InstanceID:  spec.ID + "-engine",
		Engine:      spec.Engine,
		Environment: cloneStringMap(surface.Environment),
	}
	instance, err := client.Launch(ctx, request)
	if err != nil {
		return DisplayEngineInstance{}, err
	}
	ports := make(map[int]int, len(spec.EngineEndpoints))
	for _, endpoint := range spec.EngineEndpoints {
		ports[endpoint.Target] = endpoint.Published
	}
	return resolveDisplayEngineEndpointPorts(instance, ports), nil
}

func resolveDisplayEngineEndpointPorts(
	instance DisplayEngineInstance,
	ports map[int]int,
) DisplayEngineInstance {
	for index, endpoint := range instance.Endpoints {
		published, ok := ports[endpoint.TargetPort]
		if !ok || published == 0 {
			continue
		}
		parsed, err := url.Parse(endpoint.URL)
		if err != nil {
			continue
		}
		parsed.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(published))
		instance.Endpoints[index].URL = parsed.String()
	}
	return instance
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
