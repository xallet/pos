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
)

// TestOCIDisplaySessionSmoke exercises the real Xallet application planner,
// Docker runtime, Jangolova provider, Chromium endpoint, and authenticated VNC
// gateway. It is opt-in because it builds and starts local OCI workloads.
func TestOCIDisplaySessionSmoke(t *testing.T) {
	if os.Getenv("XALLET_OCI_DISPLAY_SMOKE") != "1" {
		t.Skip("set XALLET_OCI_DISPLAY_SMOKE=1 to run the Docker-backed display session smoke test")
	}

	providerPort := availableLoopbackPort(t)
	enginePort := availableLoopbackPort(t)
	gatewayPort := availableLoopbackPort(t)
	t.Logf("smoke ports: provider=%d engine=%d gateway=%d", providerPort, enginePort, gatewayPort)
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
	store := NewStore(HostDesktop, catalog)
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	server := NewServer(HostDesktop, catalog, store, supervisor)
	api := httptest.NewServer(server.Routes())
	defer api.Close()

	id := fmt.Sprintf("oci-smoke-%d", time.Now().Unix())
	spec := OCIDisplaySessionSpec{
		ID:               id,
		ProviderPort:     providerPort,
		GatewayPort:      gatewayPort,
		ProviderWorkload: "jangolova.engine-provider.oci",
		Engine: DisplayEngineSpec{
			Adapter: "chromium",
			Source:  "about:blank",
			Options: json.RawMessage(`{
				"address":"http://0.0.0.0:9222",
				"noSandbox":true,
				"allowRemoteDebugging":true
			}`),
		},
		EngineEndpoints: map[string]EndpointSpec{
			"automation": {
				Capability: "display.engine.automate",
				Target:     9222, Published: enginePort,
				Protocol: "http", Visibility: "private",
			},
		},
		ContainerEngine: EngineDocker,
	}
	body, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
	if session.Engine == nil || session.Engine.Status != "running" {
		t.Fatalf("engine did not reach running: %#v", session.Engine)
	}
	engineURL := displayEngineEndpointURL(session.Engine.Endpoints, "cdp")
	if !strings.Contains(engineURL, fmt.Sprintf("127.0.0.1:%d", enginePort)) {
		t.Fatalf("engine endpoint was not resolved to loopback: %q", engineURL)
	}
	if err := waitForHTTPStatus(
		ctx,
		api.Client(),
		strings.TrimRight(engineURL, "/")+"/json/version",
		http.StatusOK,
	); err != nil {
		t.Fatalf("wait for Chromium CDP endpoint: %v", err)
	}

	gatewayURL := fmt.Sprintf("http://127.0.0.1:%d/v1/vnc", gatewayPort)
	unauthorized, err := api.Client().Get(gatewayURL)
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
	upgraded, err := api.Client().Do(upgrade)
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

func displayEngineEndpointURL(endpoints []DisplayEngineEndpoint, protocol string) string {
	for _, endpoint := range endpoints {
		if endpoint.Protocol == protocol {
			return endpoint.URL
		}
	}
	return ""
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
