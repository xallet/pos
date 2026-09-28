package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xallet/xallet/internal/display"
)

var displayInteractionHandlePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,127}$`)
var xrandrMonitorPattern = regexp.MustCompile(`^\s*\d+:\s+[+*]*([^ ]+)\s+(\d+)/(\d+)x(\d+)/(\d+)\+(\d+)\+(\d+)(?:\s+(\S+))?\s*$`)
var pulseSampleSpecPattern = regexp.MustCompile(`^(\S+)\s+(\d+)ch\s+(\d+)Hz$`)

const (
	defaultEngineProviderCapability  = "interaction.engine.provider.oci"
	engineProviderEndpointCapability = "interaction.engine.provider"
	engineProviderBearerPurpose      = "interaction.engine.provider.bearer"
	defaultDisplayTargetCapability   = "display.target.oci"
	displayTargetSurfacePrefix       = "display.surface.consume."
	defaultVNCGatewayTokenEnv        = "XALLET_VNC_GATEWAY_TOKEN"
	displayAudioRuntimeDirectory     = "/run/xallet-audio"
	displayAudioPulseSocket          = "/run/xallet-audio/pulse/native"
)

type OCIDisplaySessionSpec struct {
	ID                 string                   `json:"id"`
	Surface            display.SurfaceSpec      `json:"surface"`
	ProviderLoad       string                   `json:"providerLoad,omitempty"`
	ProviderCapability string                   `json:"providerCapability,omitempty"`
	TargetLoad         string                   `json:"targetLoad,omitempty"`
	TargetCapability   string                   `json:"targetCapability,omitempty"`
	SurfaceLoad        string                   `json:"surfaceLoad,omitempty"`
	AudioLoad          string                   `json:"audioLoad,omitempty"`
	GatewayLoad        string                   `json:"gatewayLoad,omitempty"`
	Engine             DisplayEngineSpec        `json:"engine"`
	Target             DisplayInteractionTarget `json:"target"`
	TargetVolumes      []VolumeSpec             `json:"targetVolumes,omitempty"`
	// Deprecated: interaction providers do not own target endpoints or volumes.
	EngineEndpoints map[string]EndpointSpec `json:"engineEndpoints,omitempty"`
	// Deprecated: use targetVolumes on the Xallet-owned target load.
	EngineVolumes           []VolumeSpec `json:"engineVolumes,omitempty"`
	ProviderPort            int          `json:"providerPort,omitempty"`
	GatewayPort             int          `json:"gatewayPort,omitempty"`
	GatewayTokenEnvironment string       `json:"gatewayTokenEnvironment,omitempty"`
	ContainerEngine         EngineID     `json:"containerEngine,omitempty"`
}

type OCIDisplaySession struct {
	ID       string `json:"id"`
	PocketID string `json:"pocketId"`
	// ApplicationID remains as a read-only migration field for clients that
	// still persist the former composition name. New callers use PocketID.
	ApplicationID   string                               `json:"applicationId,omitempty"`
	Status          PocketStatus                         `json:"status"`
	ProviderLoad    string                               `json:"providerLoad"`
	TargetLoad      string                               `json:"targetLoad"`
	ProviderBaseURL string                               `json:"providerBaseUrl"`
	Surface         display.Surface                      `json:"surface"`
	Target          DisplayInteractionTarget             `json:"target"`
	Interaction     *DisplayEngineInstance               `json:"interaction,omitempty"`
	Observations    map[string]DisplaySessionObservation `json:"observations,omitempty"`
}

type OCIDisplaySessionRuntime struct {
	Spec                     OCIDisplaySessionSpec `json:"spec"`
	ProviderLoad             string                `json:"providerLoad"`
	TargetLoad               string                `json:"targetLoad"`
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
	if strings.TrimSpace(s.ProviderLoad) == "" &&
		strings.TrimSpace(s.ProviderCapability) == "" {
		return errors.New("display engine provider load or capability is required")
	}
	if strings.TrimSpace(s.Engine.Adapter) == "" {
		return errors.New("display engine adapter is required")
	}
	if strings.TrimSpace(s.Target.Kind) == "" {
		return errors.New("display interaction target kind is required")
	}
	if strings.TrimSpace(s.TargetLoad) == "" &&
		strings.TrimSpace(s.TargetCapability) == "" {
		return errors.New("display target load or capability is required")
	}
	if len(s.EngineEndpoints) > 0 {
		return errors.New("engineEndpoints is obsolete; declare endpoints on target and its load")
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

type displayEngineProviderLoad struct {
	Manifest              Manifest
	Driver                Driver
	EndpointName          string
	Endpoint              EndpointSpec
	CredentialEnvironment string
}

type displayTargetLoad struct {
	Manifest Manifest
	Driver   Driver
}

type displayOCIService struct {
	Manifest Manifest
	Driver   Driver
}

type displaySessionServices struct {
	Surface displayOCIService
	Audio   *displayOCIService
	Gateway *displayOCIService
}

func resolveDisplayEngineProviderLoad(
	catalog Catalog,
	spec OCIDisplaySessionSpec,
) (displayEngineProviderLoad, error) {
	if serviceID := strings.TrimSpace(spec.ProviderLoad); serviceID != "" {
		manifest, ok := catalog.GetByServiceID(serviceID)
		if !ok {
			return displayEngineProviderLoad{}, fmt.Errorf(
				"display engine provider load %q was not found",
				serviceID,
			)
		}
		return describeDisplayEngineProviderLoad(manifest)
	}
	capability := strings.TrimSpace(spec.withDefaults().ProviderCapability)
	matches := []Manifest{}
	for _, manifest := range catalog.List() {
		if slices.Contains(manifest.Capabilities, capability) {
			matches = append(matches, manifest)
		}
	}
	if len(matches) == 0 {
		return displayEngineProviderLoad{}, fmt.Errorf(
			"no display engine provider load advertises capability %q",
			capability,
		)
	}
	if len(matches) > 1 {
		return displayEngineProviderLoad{}, fmt.Errorf(
			"multiple display engine provider loads advertise capability %q; select providerLoad",
			capability,
		)
	}
	return describeDisplayEngineProviderLoad(matches[0])
}

func describeDisplayEngineProviderLoad(
	manifest Manifest,
) (displayEngineProviderLoad, error) {
	target, ok := manifest.Hosts[HostDesktop]
	if !ok || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverOCI {
		return displayEngineProviderLoad{}, fmt.Errorf(
			"display engine provider load %q does not define an enabled desktop OCI runner",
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
			return displayEngineProviderLoad{}, fmt.Errorf(
				"display engine provider load %q declares multiple provider endpoints",
				manifest.ServiceID,
			)
		}
		endpointName, endpoint = name, candidate
	}
	if endpointName == "" || endpoint.Protocol != "http" {
		return displayEngineProviderLoad{}, fmt.Errorf(
			"display engine provider load %q requires one HTTP endpoint with capability %q",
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
			return displayEngineProviderLoad{}, fmt.Errorf(
				"display engine provider load %q declares multiple bearer credentials",
				manifest.ServiceID,
			)
		}
		credentialEnvironment = reference.Environment
	}
	if strings.TrimSpace(credentialEnvironment) == "" {
		return displayEngineProviderLoad{}, fmt.Errorf(
			"display engine provider load %q requires an environment-backed secret with purpose %q",
			manifest.ServiceID,
			engineProviderBearerPurpose,
		)
	}
	return displayEngineProviderLoad{
		Manifest: manifest, Driver: driver,
		EndpointName: endpointName, Endpoint: endpoint,
		CredentialEnvironment: credentialEnvironment,
	}, nil
}

func resolveDisplayTargetLoad(
	catalog Catalog,
	spec OCIDisplaySessionSpec,
) (displayTargetLoad, error) {
	if serviceID := strings.TrimSpace(spec.TargetLoad); serviceID != "" {
		manifest, ok := catalog.GetByServiceID(serviceID)
		if !ok {
			return displayTargetLoad{}, fmt.Errorf(
				"display target load %q was not found",
				serviceID,
			)
		}
		return describeDisplayTargetLoad(manifest)
	}
	capability := strings.TrimSpace(spec.withDefaults().TargetCapability)
	matches := []Manifest{}
	for _, manifest := range catalog.List() {
		if slices.Contains(manifest.Capabilities, capability) {
			matches = append(matches, manifest)
		}
	}
	if len(matches) == 0 {
		return displayTargetLoad{}, fmt.Errorf(
			"no display target load advertises capability %q",
			capability,
		)
	}
	if len(matches) > 1 {
		return displayTargetLoad{}, fmt.Errorf(
			"multiple display target loads advertise capability %q; select targetLoad",
			capability,
		)
	}
	return describeDisplayTargetLoad(matches[0])
}

func describeDisplayTargetLoad(manifest Manifest) (displayTargetLoad, error) {
	target, ok := manifest.Hosts[HostDesktop]
	if !ok || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverOCI {
		return displayTargetLoad{}, fmt.Errorf(
			"display target load %q does not define an enabled desktop OCI runner",
			manifest.ServiceID,
		)
	}
	return displayTargetLoad{Manifest: manifest, Driver: *target.Driver}, nil
}

func resolveDisplaySessionServices(
	catalog Catalog,
	spec OCIDisplaySessionSpec,
) (displayEngineProviderLoad, displayTargetLoad, displaySessionServices, error) {
	provider, err := resolveDisplayEngineProviderLoad(catalog, spec)
	if err != nil {
		return displayEngineProviderLoad{}, displayTargetLoad{}, displaySessionServices{}, err
	}
	target, err := resolveDisplayTargetLoad(catalog, spec)
	if err != nil {
		return displayEngineProviderLoad{}, displayTargetLoad{}, displaySessionServices{}, err
	}
	surfaceCapability := "display.surface.oci." + string(spec.Surface.Backend())
	surface, err := resolveDisplayOCIService(catalog, spec.SurfaceLoad, surfaceCapability, "surface")
	if err != nil {
		return displayEngineProviderLoad{}, displayTargetLoad{}, displaySessionServices{}, err
	}
	services := displaySessionServices{Surface: surface}
	if spec.Surface.Audio.Enabled() {
		audio, err := resolveDisplayOCIService(catalog, spec.AudioLoad, "display.audio.private", "audio")
		if err != nil {
			return displayEngineProviderLoad{}, displayTargetLoad{}, displaySessionServices{}, err
		}
		services.Audio = &audio
	}
	if spec.Surface.Placement == display.SurfaceOCIX11 {
		gateway, err := resolveDisplayOCIService(catalog, spec.GatewayLoad, "display.transport.vnc.websocket.authenticated", "VNC gateway")
		if err != nil {
			return displayEngineProviderLoad{}, displayTargetLoad{}, displaySessionServices{}, err
		}
		services.Gateway = &gateway
	}
	return provider, target, services, nil
}

func resolveDisplayOCIService(
	catalog Catalog,
	serviceID, capability, role string,
) (displayOCIService, error) {
	if serviceID != "" {
		manifest, found := catalog.GetByServiceID(strings.TrimSpace(serviceID))
		if !found {
			return displayOCIService{}, fmt.Errorf("display %s service %q was not found", role, serviceID)
		}
		return describeDisplayOCIService(manifest, capability, role)
	}
	matches := []Manifest{}
	for _, manifest := range catalog.List() {
		if slices.Contains(manifest.Capabilities, capability) {
			matches = append(matches, manifest)
		}
	}
	if len(matches) == 0 {
		return displayOCIService{}, fmt.Errorf("no display %s service advertises capability %q", role, capability)
	}
	if len(matches) > 1 {
		return displayOCIService{}, fmt.Errorf("multiple display %s services advertise capability %q; select an explicit load", role, capability)
	}
	return describeDisplayOCIService(matches[0], capability, role)
}

func describeDisplayOCIService(manifest Manifest, capability, role string) (displayOCIService, error) {
	if !slices.Contains(manifest.Capabilities, capability) {
		return displayOCIService{}, fmt.Errorf("display %s service %q does not advertise capability %q", role, manifest.ServiceID, capability)
	}
	target, found := manifest.Hosts[HostDesktop]
	if !found || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverOCI {
		return displayOCIService{}, fmt.Errorf("display %s service %q does not define an enabled desktop OCI runner", role, manifest.ServiceID)
	}
	return displayOCIService{Manifest: manifest, Driver: cloneDisplayDriver(*target.Driver)}, nil
}

// BuildOCIDisplaySessionPocket composes the local display runtime from the
// registry as one display-domain Pocket. The surface, target, interaction
// provider, audio, and viewer gateway are container Items which materialize
// Loads; image definitions remain inside their registry services.
func BuildOCIDisplaySessionPocket(
	spec OCIDisplaySessionSpec,
	catalog Catalog,
) (PocketSpec, error) {
	spec = spec.withDefaults()
	if err := spec.validate(); err != nil {
		return PocketSpec{}, err
	}
	provider, target, services, err := resolveDisplaySessionServices(catalog, spec)
	if err != nil {
		return PocketSpec{}, err
	}
	return buildOCIDisplaySessionPocket(spec, provider, target, services)
}

func buildOCIDisplaySessionPocket(
	spec OCIDisplaySessionSpec,
	provider displayEngineProviderLoad,
	target displayTargetLoad,
	components displaySessionServices,
) (PocketSpec, error) {
	if err := validateDisplayTargetSurfaceCapability(
		target.Manifest,
		spec.Surface.Backend(),
	); err != nil {
		return PocketSpec{}, err
	}
	sessionEngine := spec.ContainerEngine
	if sessionEngine == "" {
		providerEngine := provider.Driver.Engine.Pin
		targetEngine := target.Driver.Engine.Pin
		if providerEngine != "" && targetEngine != "" && providerEngine != targetEngine {
			return PocketSpec{}, fmt.Errorf(
				"display provider engine %s conflicts with target engine %s; select compatible loads",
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
		return PocketSpec{}, errors.New(
			"display session requires containerEngine or a provider or target load pinned to one OCI engine",
		)
	}
	placement := EnginePlacement{Pin: sessionEngine}
	providerEndpoints := cloneEndpointSpecs(provider.Driver.Endpoints)
	providerEndpoint := providerEndpoints[provider.EndpointName]
	if spec.ProviderPort > 0 {
		providerEndpoint.Published = spec.ProviderPort
	}
	if providerEndpoint.Published == 0 {
		return PocketSpec{}, errors.New("display engine provider endpoint requires a published port")
	}
	if spec.Surface.Placement == display.SurfaceOCIX11 &&
		providerEndpoint.Published == spec.GatewayPort {
		return PocketSpec{}, errors.New("display engine provider and gateway published ports must be unique")
	}
	providerEndpoint.Visibility = "private"
	providerEndpoints[provider.EndpointName] = providerEndpoint
	providerPlacement := EnginePlacement{
		Pin:     sessionEngine,
		Require: append([]string(nil), provider.Driver.Engine.Require...),
	}
	surfaceService, surface, err := buildOCIDisplaySessionSurface(spec, placement, components.Surface)
	if err != nil {
		return PocketSpec{}, err
	}
	targetService, err := buildOCIDisplaySessionTarget(
		spec,
		target,
		surfaceService,
		surface,
		sessionEngine,
	)
	if err != nil {
		return PocketSpec{}, err
	}
	services := map[string]PocketItem{
		"surface": surfaceService,
		"target":  displayContainerItem("target", target.Manifest.Name, target.Manifest.ServiceID, targetService),
		"engine-provider": displayContainerItem("engine-provider", provider.Manifest.Name, provider.Manifest.ServiceID, PocketItem{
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
			Extension: PocketItemExtension{
				Engine:    providerPlacement,
				Endpoints: providerEndpoints,
			},
		}),
	}
	if spec.Surface.Audio.Enabled() {
		if components.Audio == nil {
			return PocketSpec{}, errors.New("display audio service is required when audio is requested")
		}
		services["audio"] = buildOCIDisplaySessionAudio(spec, placement, *components.Audio)
	}
	if spec.Surface.Placement == display.SurfaceOCIX11 {
		if components.Gateway == nil {
			return PocketSpec{}, errors.New("display VNC gateway service is required for OCI X11")
		}
		services["vnc-gateway"] = buildOCIDisplaySessionVNCGateway(spec, placement, *components.Gateway)
	}
	pocket := PocketSpec{
		Name: "display-session-" + spec.ID,
		Networks: map[string]NetworkSpec{
			"display": {Internal: true},
			"ingress": {},
		},
		Items: services,
	}
	pocket.Extension.Mode = "strict"
	pocket.Extension.Domain = pocket.Name + ".xt"
	pocket.Extension.Placement.Strategy = "prefer-local"
	return pocket, nil
}

// displayContainerItem marks a service-backed display component as an OCI
// container Item. It intentionally never produces an organizer: organizers
// are reserved for external desired-state reconcilers such as Terraform or
// Kubernetes, not for the compositor, target, gateway, or provider process.
func displayContainerItem(id, name, source string, item PocketItem) PocketItem {
	item.ID = id
	item.Kind = PocketItemContainer
	item.Materialization = PocketItemMaterializesLoad
	item.Name = strings.TrimSpace(name)
	item.Source = strings.TrimSpace(source)
	return item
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
		"display target load %q does not advertise capability %q",
		manifest.ServiceID,
		required,
	)
}

func buildOCIDisplaySessionTarget(
	spec OCIDisplaySessionSpec,
	target displayTargetLoad,
	surfaceService PocketItem,
	surface display.Surface,
	sessionEngine EngineID,
) (PocketItem, error) {
	if target.Driver.Replicas > 1 {
		return PocketItem{}, errors.New("display target load must use exactly one replica")
	}
	endpoints := cloneEndpointSpecs(target.Driver.Endpoints)
	for name, endpoint := range endpoints {
		endpoint.Published = 0
		endpoint.Visibility = "application"
		endpoints[name] = endpoint
	}
	if err := validateDisplayInteractionTarget(spec.Target, endpoints); err != nil {
		return PocketItem{}, err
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
			return PocketItem{}, err
		}
	}
	if spec.Surface.Audio.Enabled() {
		audioMount := displayAudioRuntimeMount(spec)
		var err error
		volumes, err = attachDisplaySurfaceVolume(volumes, audioMount)
		if err != nil {
			return PocketItem{}, fmt.Errorf("attach display audio runtime: %w", err)
		}
		environment["PULSE_SERVER"] = "unix:" + displayAudioPulseSocket
		environment["XALLET_AUDIO_RUNTIME_DIR"] = displayAudioRuntimeDirectory
	}
	resources := target.Driver.Resources
	resources.GPUs = append([]string(nil), resources.GPUs...)
	engineRequirements := append([]string(nil), target.Driver.Engine.Require...)
	if spec.Surface.GPUEnabled {
		if len(resources.GPUs) == 0 {
			resources.GPUs = []string{"all"}
		}
		if !slices.Contains(engineRequirements, "device.gpu") {
			engineRequirements = append(engineRequirements, "device.gpu")
		}
	}
	dependsOn := map[string]Dependency{"surface": {Condition: "service_healthy"}}
	if spec.Surface.Audio.Enabled() {
		dependsOn["audio"] = Dependency{Condition: "service_healthy"}
	}
	return PocketItem{
		Image:       target.Driver.Image,
		Build:       cloneImageBuildSpec(target.Driver.Build),
		PullPolicy:  target.Driver.PullPolicy,
		Platform:    target.Driver.Platform,
		Command:     append([]string(nil), target.Driver.Args...),
		Environment: environment,
		Volumes:     volumes,
		Secrets:     cloneSecretReferences(target.Driver.Secrets),
		Networks:    []string{"display", "ingress"},
		DependsOn:   dependsOn,
		Resources:   resources,
		Devices:     append([]DeviceSpec(nil), target.Driver.Devices...),
		Health:      cloneContainerHealthSpec(target.Driver.ContainerHealth),
		User:        target.Driver.User,
		WorkingDir:  target.Driver.WorkingDir,
		ReadOnly:    target.Driver.ReadOnly,
		Replicas:    target.Driver.Replicas,
		Extension: PocketItemExtension{
			Engine: EnginePlacement{
				Pin:     sessionEngine,
				Require: engineRequirements,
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
				"display target endpoint %q is not declared by the target load",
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
				"display target endpoint %q URL port must match load target port %d",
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
	service displayOCIService,
) (PocketItem, display.Surface, error) {
	surface := display.Surface{
		ID: spec.Surface.ID, Placement: spec.Surface.Placement,
		Backend: spec.Surface.Backend(), LoadID: "display-session-" + spec.ID,
		RequestedMonitors:     append([]display.Monitor(nil), spec.Surface.Monitors...),
		Monitors:              append([]display.Monitor(nil), spec.Surface.Monitors...),
		RequestedAcceleration: spec.Surface.Acceleration,
		RequestedAudio:        spec.Surface.Audio,
	}
	accelerationCapability := "display.acceleration.software"
	if spec.Surface.GPUEnabled {
		accelerationCapability = "display.acceleration.gpu.requested"
	}
	if spec.Surface.Placement == display.SurfaceOCIWayland {
		runtimeVolume := displaySurfaceLoadID(spec.Surface.ID) + "-wayland-runtime"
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
		surface.Capabilities = append([]string(nil), service.Manifest.Capabilities...)
		surface.Capabilities = append(surface.Capabilities, accelerationCapability)
		if len(spec.Surface.Monitors) > 1 {
			surface.Capabilities = append(surface.Capabilities, "display.surface.multi-monitor")
		}
		appendRequestedAudioCapabilities(&surface)
		item := displayContainerItemFromService("surface", service, placement)
		if spec.Surface.OCIImage != "" {
			item.Image = spec.Surface.OCIImage
		}
		item.Environment = mergeDisplayEnvironment(item.Environment, map[string]string{
			"WAYLAND_DISPLAY": spec.Surface.WaylandDisplay,
			"XDG_RUNTIME_DIR": spec.Surface.RuntimeDirectory,
			"SURFACE_WIDTH":   strconv.Itoa(spec.Surface.Width),
			"SURFACE_HEIGHT":  strconv.Itoa(spec.Surface.Height),
			"MONITOR_LAYOUT":  displayMonitorLayout(spec.Surface.Monitors),
		})
		item.Volumes = append(item.Volumes, runtimeMount)
		item.Networks = []string{"display"}
		return item, surface, nil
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
	surface.Capabilities = append([]string(nil), service.Manifest.Capabilities...)
	surface.Capabilities = append(surface.Capabilities, accelerationCapability, "display.transport.vnc.websocket.authenticated")
	if len(spec.Surface.Monitors) > 1 {
		surface.Capabilities = append(surface.Capabilities, "display.surface.multi-monitor")
	}
	appendRequestedAudioCapabilities(&surface)
	item := displayContainerItemFromService("surface", service, placement)
	if spec.Surface.OCIImage != "" {
		item.Image = spec.Surface.OCIImage
	}
	item.Environment = mergeDisplayEnvironment(item.Environment, map[string]string{
		"DISPLAY_NUMBER": strconv.Itoa(spec.Surface.DisplayNumber),
		"GEOMETRY":       geometry,
		"MONITOR_LAYOUT": displayMonitorLayout(spec.Surface.Monitors),
		"VNC_PORT":       strconv.Itoa(5900 + spec.Surface.DisplayNumber),
	})
	item.Networks = []string{"display"}
	item.Extension.Endpoints = map[string]EndpointSpec{
		"x11": {Target: 6000 + spec.Surface.DisplayNumber, Protocol: "tcp", Visibility: "application"},
		"vnc": {Target: 5900 + spec.Surface.DisplayNumber, Protocol: "tcp", Visibility: "application"},
	}
	return item, surface, nil
}

func displayContainerItemFromService(id string, service displayOCIService, placement EnginePlacement) PocketItem {
	driver := service.Driver
	engine := cloneEnginePlacement(driver.Engine)
	if placement.Pin != "" {
		engine.Pin = placement.Pin
		engine.Prefer = nil
	}
	if len(placement.Require) > 0 {
		engine.Require = append(engine.Require, placement.Require...)
	}
	return displayContainerItem(id, service.Manifest.Name, service.Manifest.ServiceID, PocketItem{
		Image: driver.Image, Build: cloneImageBuildSpec(driver.Build), PullPolicy: driver.PullPolicy,
		Platform: driver.Platform, Command: append([]string(nil), driver.Args...),
		Environment: cloneStringMap(driver.Environment), Volumes: append([]VolumeSpec(nil), driver.Volumes...),
		Secrets: cloneSecretReferences(driver.Secrets), Resources: driver.Resources,
		Devices: append([]DeviceSpec(nil), driver.Devices...), Health: cloneContainerHealthSpec(driver.ContainerHealth),
		User: driver.User, WorkingDir: driver.WorkingDir, ReadOnly: driver.ReadOnly, Replicas: driver.Replicas,
		Extension: PocketItemExtension{Engine: engine, Endpoints: cloneEndpointSpecs(driver.Endpoints)},
	})
}

func displayAudioRuntimeMount(spec OCIDisplaySessionSpec) VolumeSpec {
	return VolumeSpec{
		Source: displaySurfaceLoadID(spec.Surface.ID) + "-audio-runtime",
		Target: displayAudioRuntimeDirectory, Type: "named", Lifecycle: "application",
	}
}

func buildOCIDisplaySessionAudio(spec OCIDisplaySessionSpec, placement EnginePlacement, service displayOCIService) PocketItem {
	audio := spec.Surface.Audio
	item := displayContainerItemFromService("audio", service, placement)
	item.Environment = mergeDisplayEnvironment(item.Environment, map[string]string{
		"XALLET_AUDIO_RUNTIME_DIR": displayAudioRuntimeDirectory,
		"PULSE_SERVER":             "unix:" + displayAudioPulseSocket,
		"AUDIO_SAMPLE_FORMAT":      audio.Format.SampleFormat,
		"AUDIO_SAMPLE_RATE":        strconv.Itoa(audio.Format.SampleRate),
		"AUDIO_CHANNELS":           strconv.Itoa(audio.Format.Channels),
		"AUDIO_OUTPUT_DEVICE":      defaultString(audio.OutputDevice, "xallet_output"),
		"AUDIO_INPUT_DEVICE":       defaultString(audio.InputDevice, "xallet_microphone"),
		"AUDIO_OUTPUT_LEVEL":       strconv.Itoa(audio.OutputLevel),
		"AUDIO_INPUT_LEVEL":        strconv.Itoa(audio.InputLevel),
		"AUDIO_OUTPUT_MUTED":       strconv.FormatBool(audio.OutputMuted),
		"AUDIO_INPUT_MUTED":        strconv.FormatBool(audio.InputMuted),
	})
	item.Volumes = append(item.Volumes, displayAudioRuntimeMount(spec))
	item.Networks = []string{"display"}
	return item
}

func appendRequestedAudioCapabilities(surface *display.Surface) {
	if surface == nil || !surface.RequestedAudio.Enabled() {
		return
	}
	surface.Capabilities = append(surface.Capabilities, "display.audio.private")
	if surface.RequestedAudio.Playback {
		surface.Capabilities = append(surface.Capabilities, display.AudioGrantPlayback+".requested")
	}
	if surface.RequestedAudio.Microphone {
		surface.Capabilities = append(surface.Capabilities, display.AudioGrantMicrophone+".requested")
	}
	if surface.RequestedAudio.SystemCapture {
		surface.Capabilities = append(surface.Capabilities, display.AudioGrantSystemCapture+".requested")
	}
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func buildOCIDisplaySessionVNCGateway(
	spec OCIDisplaySessionSpec,
	placement EnginePlacement,
	service displayOCIService,
) PocketItem {
	item := displayContainerItemFromService("vnc-gateway", service, placement)
	item.Environment = mergeDisplayEnvironment(item.Environment, map[string]string{
		"XALLET_VNC_GATEWAY_BIND": "0.0.0.0:6080",
		"XALLET_VNC_UPSTREAM":     "surface:" + strconv.Itoa(5900+spec.Surface.DisplayNumber),
	})
	if item.Secrets == nil {
		item.Secrets = map[string]SecretReference{}
	}
	item.Secrets["XALLET_VNC_GATEWAY_TOKEN"] = SecretReference{Environment: spec.GatewayTokenEnvironment, Required: true}
	item.Networks = []string{"display", "ingress"}
	item.DependsOn = map[string]Dependency{"surface": {Condition: "service_healthy"}}
	endpoint := item.Extension.Endpoints["vnc-websocket"]
	endpoint.Capability = "display.vnc.connect"
	endpoint.Target = 6080
	endpoint.Published = spec.GatewayPort
	endpoint.Protocol = "ws"
	endpoint.Visibility = "private"
	item.Extension.Endpoints = map[string]EndpointSpec{"vnc-websocket": endpoint}
	return item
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
	provider, target, services, err := resolveDisplaySessionServices(s.catalog, spec)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	// Persist the selected service IDs so later observation/recovery keeps the
	// exact registry components that composed this Pocket, even if another
	// registry source later adds a capability-compatible alternative.
	spec.SurfaceLoad = services.Surface.Manifest.ServiceID
	if services.Audio != nil {
		spec.AudioLoad = services.Audio.Manifest.ServiceID
	}
	if services.Gateway != nil {
		spec.GatewayLoad = services.Gateway.Manifest.ServiceID
	}
	providerPort := provider.Endpoint.Published
	if spec.ProviderPort > 0 {
		providerPort = spec.ProviderPort
	}
	if spec.Surface.Placement == display.SurfaceOCIX11 &&
		os.Getenv(spec.GatewayTokenEnvironment) == "" {
		return OCIDisplaySession{}, fmt.Errorf(
			"VNC gateway token environment %s is not set",
			spec.GatewayTokenEnvironment,
		)
	}
	if err := s.authorizeDisplayAudio(spec); err != nil {
		return OCIDisplaySession{}, fmt.Errorf("authorize display audio: %w", err)
	}
	inventories := s.supervisor.engineInventory(ctx)
	pocket, err := buildOCIDisplaySessionPocket(spec, provider, target, services)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	if spec.Surface.Acceleration.Policy == display.AccelerationAuto {
		engineID := pocket.Items["target"].Extension.Engine.Pin
		for _, inventory := range inventories {
			if inventory.EngineID == engineID && inventory.Available &&
				slices.Contains(inventory.Capabilities, "device.gpu") {
				spec.Surface.GPUEnabled = true
				pocket, err = buildOCIDisplaySessionPocket(spec, provider, target, services)
				if err != nil {
					return OCIDisplaySession{}, err
				}
				break
			}
		}
	}
	plan, err := s.supervisor.planPocket(ctx, pocket)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	if _, err := s.store.SavePocket(pocket, plan); err != nil {
		return OCIDisplaySession{}, err
	}
	if _, err := s.store.SetPocketDisplaySession(pocket.Name, OCIDisplaySessionRuntime{
		Spec:                     spec,
		ProviderLoad:             provider.Manifest.ServiceID,
		TargetLoad:               target.Manifest.ServiceID,
		ProviderBaseURL:          fmt.Sprintf("http://127.0.0.1:%d", providerPort),
		ProviderTokenEnvironment: provider.CredentialEnvironment,
		InteractionInstanceID:    displayInteractionInstanceID(spec.ID),
	}); err != nil {
		return OCIDisplaySession{}, err
	}
	if _, err := s.store.SetPocketDesired(pocket.Name, PocketRunning); err != nil {
		return OCIDisplaySession{}, err
	}
	record, err := s.pocketController.Up(ctx, pocket.Name)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	_, sessionSurface, err := buildOCIDisplaySessionSurface(spec, EnginePlacement{}, services.Surface)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	session := OCIDisplaySession{
		ID: spec.ID, PocketID: pocket.Name, ApplicationID: pocket.Name, Status: record.Status,
		ProviderLoad:    provider.Manifest.ServiceID,
		TargetLoad:      target.Manifest.ServiceID,
		ProviderBaseURL: fmt.Sprintf("http://127.0.0.1:%d", providerPort),
		Surface:         sessionSurface,
		Target:          spec.Target,
	}
	providerCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := s.waitForDisplayProvider(providerCtx, session.ProviderBaseURL, displayProviderReadinessLoad(pocket.Name, provider.Manifest.ServiceID)); err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("wait for display engine provider: %w", err)
	}
	interaction := DisplayEngineInstance{}
	interactionProvider, err := s.supervisor.interactionEngineProvider(
		session.ProviderBaseURL, provider.CredentialEnvironment, s.displayProviderHTTPClient,
	)
	if err == nil {
		var interactionValue DisplayEngineInstance
		interactionValue, err = interactionProvider.Connect(providerCtx, DisplayEngineConnectRequest{
			InstanceID: displayInteractionInstanceID(spec.ID), Engine: spec.Engine, Target: spec.Target,
		})
		if err == nil {
			interaction = interactionValue
		}
	}
	if err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("connect interaction engine: %w", err)
	}
	session.Interaction = &interaction
	if observed, observeErr := s.pocketController.Observe(ctx, pocket.Name); observeErr == nil {
		record = observed
	}
	effectiveMonitors, err := observeOCIDisplaySessionMonitors(ctx, s.pocketController, record, session.Surface)
	if err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("observe display monitor layout: %w", err)
	}
	session.Surface.Monitors = effectiveMonitors
	acceleration, accelerationCapabilities, err := observeOCIDisplaySessionAcceleration(
		ctx, s.pocketController, record, spec.Surface.Acceleration,
	)
	if err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("observe display acceleration: %w", err)
	}
	session.Surface.Acceleration = acceleration
	session.Surface.Capabilities = append(session.Surface.Capabilities, accelerationCapabilities...)
	if spec.Surface.Audio.Enabled() {
		audio, audioCapabilities, audioErr := observeOCIDisplaySessionAudio(
			ctx, s.pocketController, record, spec.Surface.Audio,
		)
		if audioErr != nil {
			_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
			return OCIDisplaySession{}, fmt.Errorf("observe display audio: %w", audioErr)
		}
		session.Surface.Audio = audio
		session.Surface.Capabilities = append(session.Surface.Capabilities, audioCapabilities...)
	}
	session.Observations = displaySessionObservations(record, &interaction, time.Now().UTC())
	return session, nil
}

func (s *Server) stopOCIDisplaySession(
	ctx context.Context,
	id string,
) error {
	applicationID := "display-session-" + id
	record, getErr := s.store.GetPocketRuntime(applicationID)
	if getErr != nil {
		return getErr
	}
	if _, err := s.store.SetPocketDesired(applicationID, PocketStopped); err != nil {
		return err
	}
	disconnectErr := s.disconnectOCIDisplaySession(ctx, record)
	_, downErr := s.pocketController.Down(ctx, applicationID)
	s.auditDisplayAudioStopped(record.DisplaySession)
	return errors.Join(disconnectErr, downErr)
}

func (s *Server) disconnectOCIDisplaySession(ctx context.Context, record PocketRuntimeRecord) error {
	runtimeSpec := record.DisplaySession
	if runtimeSpec == nil {
		return nil
	}
	client, err := s.supervisor.interactionEngineProvider(
		runtimeSpec.ProviderBaseURL, runtimeSpec.ProviderTokenEnvironment, s.displayProviderHTTPClient,
	)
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
	record, err := s.store.GetPocketRuntime("display-session-" + id)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	runtimeSpec := record.DisplaySession
	if runtimeSpec == nil {
		return OCIDisplaySession{}, errors.New("application is not an OCI display session")
	}
	record, observeErr := s.pocketController.Observe(ctx, record.ID)
	effectiveSpec := runtimeSpec.Spec
	effectiveSpec.Surface.GPUEnabled = len(record.Spec.Items["target"].Resources.GPUs) > 0
	_, _, services, serviceErr := resolveDisplaySessionServices(s.catalog, effectiveSpec)
	if serviceErr != nil {
		return OCIDisplaySession{}, serviceErr
	}
	_, surface, err := buildOCIDisplaySessionSurface(effectiveSpec, EnginePlacement{}, services.Surface)
	if err != nil {
		return OCIDisplaySession{}, err
	}
	session := OCIDisplaySession{
		ID: id, PocketID: record.ID, ApplicationID: record.ID, Status: record.Status,
		ProviderLoad:    runtimeSpec.ProviderLoad,
		TargetLoad:      runtimeSpec.TargetLoad,
		ProviderBaseURL: runtimeSpec.ProviderBaseURL,
		Surface:         surface, Target: runtimeSpec.Spec.Target,
	}
	if record.Status == PocketRunning {
		if monitors, monitorErr := observeOCIDisplaySessionMonitors(ctx, s.pocketController, record, session.Surface); monitorErr == nil {
			session.Surface.Monitors = monitors
		}
		if acceleration, capabilities, accelerationErr := observeOCIDisplaySessionAcceleration(
			ctx, s.pocketController, record, runtimeSpec.Spec.Surface.Acceleration,
		); accelerationErr == nil {
			session.Surface.Acceleration = acceleration
			session.Surface.Capabilities = append(session.Surface.Capabilities, capabilities...)
		}
		if runtimeSpec.Spec.Surface.Audio.Enabled() {
			if audio, capabilities, audioErr := observeOCIDisplaySessionAudio(
				ctx, s.pocketController, record, runtimeSpec.Spec.Surface.Audio,
			); audioErr == nil {
				session.Surface.Audio = audio
				session.Surface.Capabilities = append(session.Surface.Capabilities, capabilities...)
			}
		}
	}
	var interaction *DisplayEngineInstance
	providerObservationError := ""
	if client, clientErr := s.supervisor.interactionEngineProvider(
		runtimeSpec.ProviderBaseURL, runtimeSpec.ProviderTokenEnvironment, s.displayProviderHTTPClient,
	); clientErr == nil {
		if value, instanceErr := client.Instance(ctx, runtimeSpec.InteractionInstanceID); instanceErr == nil {
			interaction = &value
			session.Interaction = interaction
		} else {
			providerObservationError = instanceErr.Error()
		}
	} else {
		providerObservationError = clientErr.Error()
	}
	session.Observations = displaySessionObservations(record, interaction, time.Now().UTC())
	if providerObservationError != "" {
		providerObservation := session.Observations["provider"]
		providerObservation.Reason = providerObservationError
		session.Observations["provider"] = providerObservation
	}
	return session, observeErr
}

func observeOCIDisplaySessionMonitors(
	ctx context.Context,
	controller *PocketController,
	record PocketRuntimeRecord,
	surface display.Surface,
) ([]display.Monitor, error) {
	if controller == nil {
		return nil, errors.New("application controller is unavailable")
	}
	instanceID := ""
	for _, instance := range record.Loads {
		if instance.ServiceID == "surface" && instance.Status == LoadRunning {
			instanceID = instance.ID
			break
		}
	}
	if instanceID == "" {
		return nil, errors.New("running surface instance is unavailable")
	}
	requested := append([]display.Monitor(nil), surface.RequestedMonitors...)
	if len(requested) == 0 {
		requested = append([]display.Monitor(nil), surface.Monitors...)
	}
	var output string
	var err error
	switch surface.Backend {
	case display.SurfaceBackendX11:
		displayValue := record.Spec.Items["surface"].Environment["DISPLAY_NUMBER"]
		output, err = controller.Exec(ctx, record.ID, instanceID, []string{
			"xrandr", "--display", ":" + displayValue, "--listmonitors",
		})
		if err != nil {
			return nil, err
		}
		return parseX11MonitorLayout(output, requested)
	case display.SurfaceBackendWayland:
		runtimeDirectory := record.Spec.Items["surface"].Environment["XDG_RUNTIME_DIR"]
		output, err = controller.Exec(ctx, record.ID, instanceID, []string{
			"swaymsg", "--socket", runtimeDirectory + "/sway-ipc.sock",
			"--type", "get_outputs", "--raw",
		})
		if err != nil {
			return nil, err
		}
		return parseWaylandMonitorLayout([]byte(output), requested)
	default:
		return requested, nil
	}
}

func parseX11MonitorLayout(output string, requested []display.Monitor) ([]display.Monitor, error) {
	observed := map[string]display.Monitor{}
	for _, line := range strings.Split(output, "\n") {
		match := xrandrMonitorPattern.FindStringSubmatch(line)
		if len(match) != 9 {
			continue
		}
		values := make([]int, 6)
		for index := range values {
			value, err := strconv.Atoi(match[index+2])
			if err != nil {
				return nil, fmt.Errorf("decode X11 monitor %q: %w", match[1], err)
			}
			values[index] = value
		}
		scaleX := float64(values[0]) * 25.4 / (float64(values[1]) * 96)
		scaleY := float64(values[2]) * 25.4 / (float64(values[3]) * 96)
		observed[match[1]] = display.Monitor{
			ID: match[1], Width: values[0], Height: values[2], X: values[4], Y: values[5],
			Scale: (scaleX + scaleY) / 2, Transform: "normal", Primary: match[8] != "",
		}
	}
	effective := make([]display.Monitor, 0, len(requested))
	for _, monitor := range requested {
		value, ok := observed[monitor.ID]
		if !ok || value.X != monitor.X || value.Y != monitor.Y || value.Width != monitor.Width || value.Height != monitor.Height ||
			math.Abs(value.Scale-monitor.Scale) > 0.05 || value.Primary != monitor.Primary {
			return nil, fmt.Errorf("X11 monitor %q does not match requested geometry", monitor.ID)
		}
		value.Scale = monitor.Scale
		effective = append(effective, value)
	}
	return effective, nil
}

func parseWaylandMonitorLayout(payload []byte, requested []display.Monitor) ([]display.Monitor, error) {
	var outputs []struct {
		Active    bool    `json:"active"`
		Scale     float64 `json:"scale"`
		Transform string  `json:"transform"`
		Rect      struct {
			X, Y, Width, Height int
		} `json:"rect"`
	}
	if err := json.Unmarshal(payload, &outputs); err != nil {
		return nil, fmt.Errorf("decode Wayland outputs: %w", err)
	}
	effective := make([]display.Monitor, 0, len(requested))
	used := make([]bool, len(outputs))
	for _, monitor := range requested {
		matched := -1
		for index, output := range outputs {
			if used[index] || !output.Active || output.Rect.X != monitor.X || output.Rect.Y != monitor.Y ||
				output.Rect.Width != monitor.Width || output.Rect.Height != monitor.Height ||
				output.Scale != monitor.Scale || output.Transform != monitor.Transform {
				continue
			}
			matched = index
			break
		}
		if matched < 0 {
			return nil, fmt.Errorf("Wayland monitor %q does not match requested effective layout", monitor.ID)
		}
		used[matched] = true
		effective = append(effective, monitor)
	}
	return effective, nil
}

func observeOCIDisplaySessionAcceleration(
	ctx context.Context,
	controller *PocketController,
	record PocketRuntimeRecord,
	request display.AccelerationRequest,
) (display.AccelerationObservation, []string, error) {
	if controller == nil {
		return display.AccelerationObservation{}, nil, errors.New("application controller is unavailable")
	}
	instanceID := ""
	for _, instance := range record.Loads {
		if instance.ServiceID == "target" && instance.Status == LoadRunning {
			instanceID = instance.ID
			break
		}
	}
	if instanceID == "" {
		return display.AccelerationObservation{}, nil, errors.New("running target instance is unavailable")
	}
	outputs := map[string]string{}
	for api, command := range map[string][]string{
		"egl":    {"sh", "-c", "eglinfo -B 2>&1 || true"},
		"opengl": {"sh", "-c", "glxinfo -B 2>&1 || true"},
		"vulkan": {"sh", "-c", "vulkaninfo --summary 2>&1 || true"},
	} {
		if output, err := controller.Exec(ctx, record.ID, instanceID, command); err == nil {
			outputs[api] = output
		}
	}
	observation := parseDisplayAcceleration(outputs)
	observation.ObservedAt = time.Now().UTC()
	if observation.Mode == "" {
		observation.Mode = "unavailable"
		observation.Reason = "no EGL, OpenGL, or Vulkan renderer probe succeeded"
	}
	if request.Policy == display.AccelerationRequired && observation.Mode != "gpu" {
		return observation, nil, fmt.Errorf("GPU acceleration is required but target renderer is %s", observation.Mode)
	}
	if request.Policy == display.AccelerationAuto && observation.Mode != "gpu" {
		observation.Reason = "GPU acceleration was unavailable; auto policy selected software rendering"
	}
	capabilities := []string{"display.acceleration." + observation.Mode}
	for _, api := range observation.APIs {
		capabilities = append(capabilities, "display.acceleration.api."+api)
	}
	return observation, capabilities, nil
}

func parseDisplayAcceleration(outputs map[string]string) display.AccelerationObservation {
	observation := display.AccelerationObservation{APIs: []string{}}
	for _, api := range []string{"egl", "opengl", "vulkan"} {
		output := strings.TrimSpace(outputs[api])
		if output == "" {
			continue
		}
		observation.APIs = append(observation.APIs, api)
		for _, line := range strings.Split(output, "\n") {
			key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok || strings.TrimSpace(value) == "" {
				continue
			}
			key = strings.ToLower(strings.TrimSpace(key))
			value = strings.TrimSpace(value)
			switch {
			case observation.Renderer == "" && (strings.Contains(key, "renderer") || key == "devicename"):
				observation.Renderer = value
			case strings.Contains(key, "driver"):
				observation.Driver = value
			case observation.Driver == "" && strings.Contains(key, "vendor"):
				observation.Driver = value
			case observation.Device == "" && strings.Contains(key, "device"):
				observation.Device = value
			}
		}
	}
	if len(observation.APIs) == 0 {
		return observation
	}
	if observation.Renderer == "" && observation.Device == "" && observation.Driver == "" {
		observation.APIs = nil
		return observation
	}
	softwareText := strings.ToLower(strings.Join([]string{
		observation.Renderer, observation.Device, observation.Driver,
		outputs["egl"], outputs["opengl"], outputs["vulkan"],
	}, " "))
	observation.Mode = "gpu"
	for _, marker := range []string{"llvmpipe", "softpipe", "swiftshader", "software rasterizer", "lavapipe", "swrast"} {
		if strings.Contains(softwareText, marker) {
			observation.Mode = "software"
			break
		}
	}
	return observation
}

func observeOCIDisplaySessionAudio(
	ctx context.Context,
	controller *PocketController,
	record PocketRuntimeRecord,
	request display.AudioRequest,
) (display.AudioObservation, []string, error) {
	if controller == nil {
		return display.AudioObservation{}, nil, errors.New("application controller is unavailable")
	}
	instanceID := ""
	for _, instance := range record.Loads {
		if instance.ServiceID == "audio" && instance.Status == LoadRunning {
			instanceID = instance.ID
			break
		}
	}
	if instanceID == "" {
		return display.AudioObservation{}, nil, errors.New("running audio instance is unavailable")
	}
	sinks, err := controller.Exec(ctx, record.ID, instanceID, []string{"pactl", "list", "short", "sinks"})
	if err != nil {
		return display.AudioObservation{}, nil, fmt.Errorf("probe audio sinks: %w", err)
	}
	sources, err := controller.Exec(ctx, record.ID, instanceID, []string{"pactl", "list", "short", "sources"})
	if err != nil {
		return display.AudioObservation{}, nil, fmt.Errorf("probe audio sources: %w", err)
	}
	observation := parsePulseAudioDevices(sinks, sources, request)
	observation.ObservedAt = time.Now().UTC()
	if !observation.Ready {
		return observation, nil, errors.New(observation.Reason)
	}
	capabilities := []string{"display.audio.private", "display.audio.backend.pulseaudio"}
	if observation.Playback {
		capabilities = append(capabilities, display.AudioGrantPlayback)
	}
	if observation.Microphone {
		capabilities = append(capabilities, display.AudioGrantMicrophone)
	}
	if observation.SystemCapture {
		capabilities = append(capabilities, display.AudioGrantSystemCapture)
	}
	return observation, capabilities, nil
}

func parsePulseAudioDevices(sinks, sources string, request display.AudioRequest) display.AudioObservation {
	observation := display.AudioObservation{Backend: "pulseaudio", Devices: []display.AudioDevice{}}
	parse := func(output, defaultKind string) {
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Split(strings.TrimSpace(line), "\t")
			if len(fields) < 5 {
				continue
			}
			kind := defaultKind
			if fields[1] == "xallet_output.monitor" {
				kind = "system-capture"
			} else if fields[1] == "xallet_microphone" {
				kind = "microphone"
			}
			device := display.AudioDevice{ID: fields[1], Kind: kind, State: strings.ToLower(fields[4])}
			if sample := pulseSampleSpecPattern.FindStringSubmatch(fields[3]); len(sample) == 4 {
				device.SampleFormat = sample[1]
				device.Channels, _ = strconv.Atoi(sample[2])
				device.SampleRate, _ = strconv.Atoi(sample[3])
			}
			observation.Devices = append(observation.Devices, device)
		}
	}
	parse(sinks, "output")
	parse(sources, "input")
	outputID := defaultString(request.OutputDevice, "xallet_output")
	inputID := defaultString(request.InputDevice, "xallet_microphone")
	for _, device := range observation.Devices {
		if device.Kind == "output" && device.ID == outputID {
			observation.Playback = request.Playback
		}
		if device.Kind == "microphone" && device.ID == inputID {
			observation.Microphone = request.Microphone
		}
		if device.Kind == "system-capture" && device.ID == outputID+".monitor" {
			observation.SystemCapture = request.SystemCapture
		}
	}
	missing := []string{}
	if request.Playback && !observation.Playback {
		missing = append(missing, "playback")
	}
	if request.Microphone && !observation.Microphone {
		missing = append(missing, "microphone")
	}
	if request.SystemCapture && !observation.SystemCapture {
		missing = append(missing, "system-output capture")
	}
	observation.Ready = len(missing) == 0
	if !observation.Ready {
		observation.Reason = "requested audio devices are unavailable: " + strings.Join(missing, ", ")
	}
	return observation
}

func displaySessionObservations(record PocketRuntimeRecord, interaction *DisplayEngineInstance, now time.Time) map[string]DisplaySessionObservation {
	observations := map[string]DisplaySessionObservation{}
	roles := []string{"surface", "target", "engine-provider"}
	if _, ok := record.Spec.Items["audio"]; ok {
		roles = append(roles, "audio")
	}
	for _, role := range roles {
		observation := DisplaySessionObservation{Status: "missing", ObservedAt: now, Reason: "service instance is missing"}
		for _, instance := range record.Loads {
			if instance.ServiceID != role {
				continue
			}
			observation.Status = string(instance.Status)
			observation.Healthy = instance.Status == LoadRunning && (record.Spec.Items[role].Health == nil || instance.Healthy)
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
	for _, record := range s.store.ListPocketRuntimes() {
		runtimeSpec := record.DisplaySession
		if runtimeSpec == nil {
			continue
		}
		if record.Desired == PocketStopped {
			if err := s.stopOCIDisplaySession(ctx, runtimeSpec.Spec.ID); err != nil {
				failures = append(failures, fmt.Errorf("reconcile display session %s stopped: %w", runtimeSpec.Spec.ID, err))
			}
			continue
		}
		observed, observeErr := s.pocketController.Observe(ctx, record.ID)
		if observeErr != nil || observed.Status != PocketRunning {
			_ = s.disconnectOCIDisplaySession(ctx, observed)
			if _, err := s.pocketController.Up(ctx, record.ID); err != nil {
				failures = append(failures, fmt.Errorf("reconcile display session %s application: %w", runtimeSpec.Spec.ID, err))
				continue
			}
		}
		client, err := s.supervisor.interactionEngineProvider(
			runtimeSpec.ProviderBaseURL, runtimeSpec.ProviderTokenEnvironment, s.displayProviderHTTPClient,
		)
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
		if err := s.waitForDisplayProvider(providerCtx, runtimeSpec.ProviderBaseURL, displayProviderReadinessLoad(record.ID, runtimeSpec.ProviderLoad)); err == nil {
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

func displayInteractionInstanceID(sessionID string) string {
	value := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(sessionID), ".", "-"))
	return "session-" + value
}

func displayProviderReadinessLoad(pocketID, providerLoad string) Manifest {
	pocketID = strings.TrimSpace(pocketID)
	return Manifest{
		ID: pocketID + ".engine-provider.readiness", ServiceID: strings.TrimSpace(providerLoad),
		ApplicationID: pocketID, ItemID: "engine-provider",
	}
}

func (s *Server) waitForDisplayProvider(ctx context.Context, baseURL string, load Manifest) error {
	if s != nil && s.displayProviderWait != nil {
		return s.displayProviderWait(ctx, baseURL)
	}
	if s == nil || s.supervisor == nil {
		return errors.New(networkHealthUnavailableMessage)
	}
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errors.New("display provider readiness requires an absolute HTTP or HTTPS URL without credentials")
	}
	port := parsed.Port()
	if port == "" {
		port = "80"
		if parsed.Scheme == "https" {
			port = "443"
		}
	}
	address := net.JoinHostPort(parsed.Hostname(), port)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	lastMessage := "display provider is not reachable"
	for {
		result := s.supervisor.probeTCPHealth(ctx, address, load)
		if result.Healthy {
			return nil
		}
		if strings.TrimSpace(result.Message) != "" {
			lastMessage = strings.TrimSpace(result.Message)
		}
		if lastMessage == networkHealthUnavailableMessage {
			return errors.New(lastMessage)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %s", ctx.Err(), lastMessage)
		case <-ticker.C:
		}
	}
}
