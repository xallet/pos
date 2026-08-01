package runtime

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

// TestOCIDisplaySessionSmoke exercises the real Xallet application planner,
// Docker runtime, registry-selected interaction provider, Chromium target,
// X11/Wayland surfaces, and authenticated X11 VNC gateway. It is opt-in because
// it builds and starts local OCI workloads.
func TestOCIDisplaySessionSmoke(t *testing.T) {
	if os.Getenv("XALLET_OCI_DISPLAY_SMOKE") != "1" {
		t.Skip("set XALLET_OCI_DISPLAY_SMOKE=1 to run the Docker-backed display session smoke test")
	}

	targetWorkload := strings.TrimSpace(os.Getenv("XALLET_OCI_DISPLAY_TARGET_WORKLOAD"))
	if targetWorkload == "" {
		targetWorkload = "xallet.chromium-target.oci"
	}
	t.Setenv("XALLET_DISPLAY_PROVIDER_TOKEN", "xallet-smoke-provider-token")
	t.Setenv(defaultVNCGatewayTokenEnv, "xallet-smoke-viewer-token")

	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewPersistentStore(HostDesktop, catalog, filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	audioGrants := createSmokeAudioGrants(t, store.ControlPlane())
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	server := NewServer(HostDesktop, catalog, store, supervisor)
	api := httptest.NewServer(server.Routes())
	defer api.Close()

	for _, placement := range []display.SurfacePlacement{
		display.SurfaceOCIX11,
		display.SurfaceOCIWayland,
	} {
		t.Run(string(placement), func(t *testing.T) {
			runOCIDisplaySessionSmoke(t, api, server, targetWorkload, placement, audioGrants)
		})
	}
}

func runOCIDisplaySessionSmoke(
	t *testing.T,
	api *httptest.Server,
	server *Server,
	targetWorkload string,
	placement display.SurfacePlacement,
	audioGrants display.AudioGrantReferences,
) {
	t.Helper()
	providerPort := availableLoopbackPort(t)
	gatewayPort := 0
	if placement == display.SurfaceOCIX11 {
		gatewayPort = availableLoopbackPort(t)
	}
	t.Logf("smoke ports: provider=%d gateway=%d target=%s", providerPort, gatewayPort, targetWorkload)
	id := fmt.Sprintf("oci-smoke-%s-%d", strings.TrimPrefix(string(placement), "oci-"), time.Now().UnixNano())
	spec := OCIDisplaySessionSpec{
		ID: id,
		Surface: display.SurfaceSpec{
			Placement: placement,
			Monitors: []display.Monitor{
				{ID: "left", Width: 960, Height: 1080, Scale: 1, Transform: "normal", Primary: true},
				{ID: "right", X: 960, Width: 960, Height: 1080, Scale: 1, Transform: "normal"},
			},
			Audio: display.AudioRequest{
				Playback: true, Microphone: true, SystemCapture: true,
				OutputLevel: 75, InputLevel: 60, InputMuted: true,
				Grants: audioGrants,
			},
		},
		ProviderPort:     providerPort,
		GatewayPort:      gatewayPort,
		ProviderWorkload: "jangolova.engine-provider.oci",
		TargetWorkload:   targetWorkload,
		Engine:           DisplayEngineSpec{Adapter: "playwright"},
		Target: DisplayInteractionTarget{
			Kind: "browser",
			Endpoints: []DisplayInteractionTargetEndpoint{{
				Name: "cdp", Protocol: "cdp", URL: "http://target:9222",
			}},
		},
		ContainerEngine: EngineDocker,
	}
	body, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		api.URL+"/api/display/sessions",
		bytes.NewReader(body),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := api.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		var message bytes.Buffer
		_, _ = message.ReadFrom(response.Body)
		t.Fatalf("create OCI display session status = %d: %s", response.StatusCode, message.String())
	}
	var session OCIDisplaySession
	if err := json.NewDecoder(response.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	defer stopSmokeDisplaySession(t, api.Client(), api.URL, id)
	if session.Interaction == nil || session.Interaction.Status != "connected" {
		t.Fatalf("interaction did not reach connected: %#v", session.Interaction)
	}
	if session.Surface.Placement != placement {
		t.Fatalf("surface placement = %q, want %q", session.Surface.Placement, placement)
	}
	if len(session.Surface.Monitors) != 2 ||
		!containsString(session.Surface.Capabilities, "display.surface.multi-monitor") {
		t.Fatalf("effective multi-monitor surface = %#v", session.Surface)
	}
	if session.Surface.Acceleration.Mode == "" || session.Surface.Acceleration.Mode == "unavailable" ||
		len(session.Surface.Acceleration.APIs) == 0 || session.Surface.Acceleration.ObservedAt.IsZero() {
		t.Fatalf("effective acceleration observation = %#v", session.Surface.Acceleration)
	}
	if !session.Surface.Audio.Ready || !session.Surface.Audio.Playback || !session.Surface.Audio.Microphone ||
		!session.Surface.Audio.SystemCapture || len(session.Surface.Audio.Devices) != 3 {
		t.Fatalf("effective audio observation = %#v", session.Surface.Audio)
	}
	record, err := server.store.GetApplication(session.ApplicationID)
	if err != nil {
		t.Fatal(err)
	}
	targetInstance := ""
	for _, instance := range record.Instances {
		if instance.ServiceID == "target" {
			targetInstance = instance.ID
			break
		}
	}
	if targetInstance == "" {
		t.Fatal("target instance is unavailable for audio socket verification")
	}
	if _, err := server.applicationController.Exec(ctx, record.ID, targetInstance, []string{
		"test", "-S", displayAudioPulseSocket,
	}); err != nil {
		t.Fatalf("authorized target cannot reach private audio socket: %v", err)
	}
	if endpoint, ok := session.Target.Endpoint("cdp"); !ok || endpoint.URL != "http://target:9222" {
		t.Fatalf("session target = %#v", session.Target)
	}
	provider, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
		BaseURL: session.ProviderBaseURL,
		Token:   "xallet-smoke-provider-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	semantic, err := provider.Call(ctx, session.Interaction.InstanceID, DisplayEngineCallRequest{
		Method: "describe",
		Params: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("describe browser through interaction provider: %v", err)
	}
	var description struct {
		Pages []json.RawMessage `json:"pages"`
	}
	if err := json.Unmarshal(semantic.Result, &description); err != nil || description.Pages == nil {
		t.Fatalf("semantic browser description = %s, %v", semantic.Result, err)
	}
	if placement == display.SurfaceOCIX11 {
		assertAuthenticatedSmokeVNC(t, ctx, api.Client(), gatewayPort)
	}
}

func createSmokeAudioGrants(t *testing.T, control *ControlPlane) display.AudioGrantReferences {
	t.Helper()
	if _, err := control.PutEntity(EntityInput{ID: "entity-display-smoke", DisplayName: "Display Smoke"}); err != nil {
		t.Fatal(err)
	}
	account, err := control.UpsertAccount(AccountLinkInput{
		AdapterID: "display", Provider: "xallet", ProviderAccountID: "display-smoke", Status: AccountActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	create := func(name, capability string) string {
		grant, grantErr := control.UpsertGrant(GrantInput{
			Name: name, AccountLinkID: account.ID, EventTypes: []string{capability},
			AllowedFields: []string{"audio"}, Approval: ApprovalAutomatic,
		})
		if grantErr != nil {
			t.Fatal(grantErr)
		}
		return grant.ID
	}
	return display.AudioGrantReferences{
		Playback:      create("Display playback", display.AudioGrantPlayback),
		Microphone:    create("Display microphone", display.AudioGrantMicrophone),
		SystemCapture: create("Display system capture", display.AudioGrantSystemCapture),
	}
}

func assertAuthenticatedSmokeVNC(
	t *testing.T,
	ctx context.Context,
	client *http.Client,
	gatewayPort int,
) {
	t.Helper()
	gatewayURL := fmt.Sprintf("http://127.0.0.1:%d/v1/vnc", gatewayPort)
	unauthorized, err := client.Get(gatewayURL)
	if err != nil {
		t.Fatalf("call VNC gateway without token: %v", err)
	}
	_ = unauthorized.Body.Close()
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized VNC gateway status = %d", unauthorized.StatusCode)
	}
	upgrade, err := http.NewRequestWithContext(ctx, http.MethodGet, gatewayURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	upgrade.Header.Set("Authorization", "Bearer xallet-smoke-viewer-token")
	upgrade.Header.Set("Connection", "Upgrade")
	upgrade.Header.Set("Upgrade", "websocket")
	upgrade.Header.Set("Sec-WebSocket-Version", "13")
	upgrade.Header.Set("Sec-WebSocket-Key", base64.StdEncoding.EncodeToString([]byte("xallet-smoke-key")))
	upgraded, err := client.Do(upgrade)
	if err != nil {
		t.Fatalf("upgrade authenticated VNC gateway: %v", err)
	}
	_ = upgraded.Body.Close()
	if upgraded.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("authenticated VNC gateway status = %d", upgraded.StatusCode)
	}
}

func availableLoopbackPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func waitForHTTPStatus(ctx context.Context, client *http.Client, address string, expected int) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == expected {
				return nil
			}
			lastErr = fmt.Errorf("status %d", response.StatusCode)
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (last response: %v)", ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}

func stopSmokeDisplaySession(t *testing.T, client *http.Client, baseURL, id string) {
	t.Helper()
	request, err := http.NewRequest(
		http.MethodDelete,
		baseURL+"/api/display/sessions/"+id,
		nil,
	)
	if err != nil {
		t.Errorf("create display session cleanup request: %v", err)
		return
	}
	response, err := client.Do(request)
	if err != nil {
		t.Errorf("stop display session: %v", err)
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Errorf("stop display session status = %d", response.StatusCode)
	}
}
