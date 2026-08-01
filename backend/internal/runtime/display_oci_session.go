package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

const (
	defaultJangolovaEngineImage = "ghcr.io/akive/jangolova-engine-runtime:latest"
	defaultProviderTokenEnv     = "XALLET_DISPLAY_PROVIDER_TOKEN"
	defaultVNCGatewayTokenEnv   = "XALLET_VNC_GATEWAY_TOKEN"
)

type OCIDisplaySessionSpec struct {
	ID                       string              `json:"id"`
	Surface                  display.SurfaceSpec `json:"surface"`
	EngineImage              string              `json:"engineImage,omitempty"`
	Engine                   DisplayEngineSpec   `json:"engine"`
	ProviderPort             int                 `json:"providerPort,omitempty"`
	CDPPort                  int                 `json:"cdpPort,omitempty"`
	GatewayPort              int                 `json:"gatewayPort,omitempty"`
	ProviderTokenEnvironment string              `json:"providerTokenEnvironment,omitempty"`
	GatewayTokenEnvironment  string              `json:"gatewayTokenEnvironment,omitempty"`
	ContainerEngine          EngineID            `json:"containerEngine,omitempty"`
}

type OCIDisplaySession struct {
	ID              string                 `json:"id"`
	ApplicationID   string                 `json:"applicationId"`
	Status          ApplicationStatus      `json:"status"`
	ProviderBaseURL string                 `json:"providerBaseUrl"`
	Surface         display.Surface        `json:"surface"`
	Engine          *DisplayEngineInstance `json:"engine,omitempty"`
}

func (s OCIDisplaySessionSpec) withDefaults() OCIDisplaySessionSpec {
	s.Surface = s.Surface.WithDefaults()
	s.Surface.ID = s.ID + "-surface"
	s.Surface.Placement = display.SurfaceOCIX11
	if s.EngineImage == "" {
		s.EngineImage = defaultJangolovaEngineImage
	}
	if s.ProviderPort == 0 {
		s.ProviderPort = 7391
	}
	if s.CDPPort == 0 {
		s.CDPPort = 9222
	}
	if s.GatewayPort == 0 {
		s.GatewayPort = 6080
	}
	if s.ProviderTokenEnvironment == "" {
		s.ProviderTokenEnvironment = defaultProviderTokenEnv
	}
	if s.GatewayTokenEnvironment == "" {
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
	if strings.TrimSpace(s.EngineImage) == "" {
		return errors.New("Jangolova engine runtime image is required")
	}
	if strings.TrimSpace(s.Engine.Adapter) == "" {
		return errors.New("display engine adapter is required")
	}
	if s.ProviderPort < 1 || s.ProviderPort > 65535 ||
		s.CDPPort < 1 || s.CDPPort > 65535 ||
		s.GatewayPort < 1 || s.GatewayPort > 65535 {
		return errors.New("display session ports must be between 1 and 65535")
	}
	if s.ProviderPort == s.CDPPort ||
		s.ProviderPort == s.GatewayPort ||
		s.CDPPort == s.GatewayPort {
		return errors.New("display session published ports must be unique")
	}
	if strings.TrimSpace(s.ProviderTokenEnvironment) == "" {
		return errors.New("provider token environment is required")
	}
	if strings.TrimSpace(s.GatewayTokenEnvironment) == "" {
		return errors.New("VNC gateway token environment is required")
	}
	return nil
}

func BuildOCIDisplaySessionApplication(spec OCIDisplaySessionSpec) (ApplicationSpec, error) {
	spec = spec.withDefaults()
	if err := spec.validate(); err != nil {
		return ApplicationSpec{}, err
	}
	displayValue := "surface:" + strconv.Itoa(spec.Surface.DisplayNumber)
	geometry := fmt.Sprintf(
		"%dx%dx%d",
		spec.Surface.Width,
		spec.Surface.Height,
		spec.Surface.Depth,
	)
	placement := EnginePlacement{
		Prefer: []EngineID{EngineDocker, EnginePodman, EngineAppleContainer},
	}
	if spec.ContainerEngine != "" {
		placement = EnginePlacement{Pin: spec.ContainerEngine}
	}
	return ApplicationSpec{
		Name: "display-session-" + spec.ID,
		Networks: map[string]NetworkSpec{
			"display": {Internal: true},
		},
		Services: map[string]ApplicationService{
			"surface": {
				Image: "xallet/display-x11:local",
				Build: &ImageBuildSpec{
					Context: "infra/display/x11",
					File:    "Containerfile",
				},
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
			},
			"engine-provider": {
				Image: spec.EngineImage,
				Command: []string{
					"serve-engine-provider", "--bind", "0.0.0.0:7391",
				},
				Environment: map[string]string{
					"DISPLAY": displayValue,
				},
				Volumes: []VolumeSpec{{
					Source:    "display-session-" + spec.ID + "-browser-profile",
					Target:    "/data/browser-profile",
					Type:      "named",
					Lifecycle: "retain",
				}},
				Secrets: map[string]SecretReference{
					"JANGOLOVA_PROVIDER_TOKEN": {
						Environment: spec.ProviderTokenEnvironment,
						Required:    true,
					},
				},
				Networks: []string{"display"},
				DependsOn: map[string]Dependency{
					"surface": {Condition: "service_healthy"},
				},
				Health: &ContainerHealthSpec{
					Command:         []string{"curl", "--fail", "http://127.0.0.1:7391/healthz"},
					IntervalSeconds: 5, TimeoutSeconds: 3, Retries: 12,
				},
				Extension: ApplicationServiceExtension{
					Engine: placement,
					Endpoints: map[string]EndpointSpec{
						"provider": {Target: 7391, Published: spec.ProviderPort, Protocol: "http", Visibility: "private"},
						"cdp":      {Target: 9222, Published: spec.CDPPort, Protocol: "http", Visibility: "private"},
					},
				},
			},
			"vnc-gateway": {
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
				Networks: []string{"display"},
				DependsOn: map[string]Dependency{
					"surface": {Condition: "service_healthy"},
				},
				Extension: ApplicationServiceExtension{
					Engine: placement,
					Endpoints: map[string]EndpointSpec{
						"vnc-websocket": {
							Capability: "display.vnc.connect",
							Target:     6080,
							Published:  spec.GatewayPort,
							Protocol:   "ws",
							Visibility: "private",
						},
					},
				},
			},
		},
	}, nil
}

func (s *Server) startOCIDisplaySession(
	ctx context.Context,
	spec OCIDisplaySessionSpec,
) (OCIDisplaySession, error) {
	spec = spec.withDefaults()
	if os.Getenv(spec.ProviderTokenEnvironment) == "" {
		return OCIDisplaySession{}, fmt.Errorf(
			"display provider token environment %s is not set",
			spec.ProviderTokenEnvironment,
		)
	}
	if os.Getenv(spec.GatewayTokenEnvironment) == "" {
		return OCIDisplaySession{}, fmt.Errorf(
			"VNC gateway token environment %s is not set",
			spec.GatewayTokenEnvironment,
		)
	}
	application, err := BuildOCIDisplaySessionApplication(spec)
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
	session := OCIDisplaySession{
		ID: spec.ID, ApplicationID: application.Name, Status: record.Status,
		ProviderBaseURL: fmt.Sprintf("http://127.0.0.1:%d", spec.ProviderPort),
		Surface: display.Surface{
			ID: spec.Surface.ID, Placement: display.SurfaceOCIX11,
			WorkloadID:  application.Name,
			Environment: map[string]string{"DISPLAY": "surface:" + strconv.Itoa(spec.Surface.DisplayNumber)},
			Endpoints: []display.Endpoint{{
				Name:       "vnc-websocket",
				Protocol:   "vnc.websocket",
				URL:        fmt.Sprintf("ws://127.0.0.1:%d/v1/vnc", spec.GatewayPort),
				Visibility: "private",
			}},
		},
	}
	providerCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := waitForDisplayProvider(providerCtx, session.ProviderBaseURL); err != nil {
		_ = s.stopOCIDisplaySession(context.Background(), spec.ID)
		return OCIDisplaySession{}, fmt.Errorf("wait for Jangolova provider: %w", err)
	}
	engine, err := launchOCIDisplaySessionEngine(providerCtx, spec)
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
) (DisplayEngineInstance, error) {
	spec = spec.withDefaults()
	token := os.Getenv(spec.ProviderTokenEnvironment)
	if token == "" {
		return DisplayEngineInstance{}, fmt.Errorf(
			"display provider token environment %s is not set",
			spec.ProviderTokenEnvironment,
		)
	}
	client, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
		BaseURL: fmt.Sprintf("http://127.0.0.1:%d", spec.ProviderPort),
		Token:   token,
	})
	if err != nil {
		return DisplayEngineInstance{}, err
	}
	request := DisplayEngineLaunchRequest{
		InstanceID: spec.ID + "-engine",
		Engine:     spec.Engine,
		Environment: map[string]string{
			"DISPLAY": "surface:" + strconv.Itoa(spec.Surface.DisplayNumber),
		},
	}
	request.Engine = containerDisplayEngineSpec(request.Engine)
	instance, err := client.Launch(ctx, request)
	if err != nil {
		return DisplayEngineInstance{}, err
	}
	return resolveDisplayEngineEndpointPorts(instance, map[int]int{9222: spec.CDPPort}), nil
}

func containerDisplayEngineSpec(engine DisplayEngineSpec) DisplayEngineSpec {
	if engine.Adapter != "chromium" {
		return engine
	}
	options := map[string]any{}
	if len(engine.Options) != 0 {
		_ = json.Unmarshal(engine.Options, &options)
	}
	if _, exists := options["address"]; !exists {
		options["address"] = "http://0.0.0.0:9222"
	}
	if _, exists := options["profileDir"]; !exists {
		options["profileDir"] = "/data/browser-profile"
	}
	if _, exists := options["noSandbox"]; !exists {
		options["noSandbox"] = true
	}
	if _, exists := options["allowRemoteDebugging"]; !exists {
		options["allowRemoteDebugging"] = true
	}
	engine.Options, _ = json.Marshal(options)
	return engine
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
