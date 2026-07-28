package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	xalletruntime "github.com/akive/xallet/backend/internal/runtime"
	qrcode "github.com/skip2/go-qrcode"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx           context.Context
	root          string
	mu            sync.Mutex
	catalog       []serviceConfig
	services      map[string]DesktopService
	gateway       *http.Server
	gatewayStatus string
	nearby        *xalletruntime.NearbyService
	inboxRoot     string
	controlPlane  *xalletruntime.ControlPlane
}

type HostInfo struct {
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Arch      string `json:"arch"`
	Workspace string `json:"workspace"`
}

type DesktopPort struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

type DesktopTarget struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Driver    string `json:"driver"`
	Action    string `json:"action"`
	Command   string `json:"command"`
	Supported bool   `json:"supported"`
	Message   string `json:"message"`
}

type DesktopService struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Summary   string          `json:"summary"`
	Category  string          `json:"category"`
	Features  []string        `json:"features,omitempty"`
	Status    string          `json:"status"`
	Message   string          `json:"message"`
	Ports     []DesktopPort   `json:"ports"`
	Targets   []DesktopTarget `json:"targets"`
	Logs      []string        `json:"logs"`
	UpdatedAt string          `json:"updatedAt"`
}

type nodeListResponse struct {
	Nodes []xalletruntime.NodeRecord `json:"nodes"`
}

type syncEventsResponse struct {
	Events     []xalletruntime.ControlEvent `json:"events"`
	NextCursor string                       `json:"nextCursor"`
}

type registryHealth struct {
	URL     string `json:"url"`
	Command string `json:"command"`
}

type installConfig struct {
	Command string   `json:"command"`
	Binary  string   `json:"binary"`
	Args    []string `json:"args"`
}

type targetConfig struct {
	ID          string            `json:"-"`
	Name        string            `json:"name"`
	Driver      string            `json:"driver"`
	Supported   *bool             `json:"supported"`
	Message     string            `json:"message"`
	Action      string            `json:"action"`
	Command     string            `json:"command"`
	CWD         string            `json:"cwd"`
	Binary      string            `json:"binary"`
	Args        []string          `json:"args"`
	Detached    bool              `json:"detached"`
	Timeout     int               `json:"timeoutSeconds"`
	Env         map[string]string `json:"env"`
	ComposeFile string            `json:"composeFile"`
	Services    []string          `json:"services"`
	Profiles    []string          `json:"profiles"`
	Install     installConfig     `json:"install"`
}

type serviceConfig struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Version      string                  `json:"version"`
	Summary      string                  `json:"summary"`
	Category     string                  `json:"category"`
	Capabilities []string                `json:"capabilities"`
	Features     []string                `json:"features"`
	Ports        []DesktopPort           `json:"ports"`
	Health       registryHealth          `json:"health"`
	Runners      map[string]targetConfig `json:"runners"`
	Source       string                  `json:"-"`
}

func NewApp() *App {
	root := findWorkspaceRoot()
	catalog, err := loadRegistry(root)
	app := &App{
		root:     root,
		catalog:  catalog,
		services: map[string]DesktopService{},
	}
	if err != nil {
		now := time.Now().UTC().Format(time.RFC3339)
		app.services["registry-error"] = DesktopService{
			ID:        "registry-error",
			Name:      "Registry Error",
			Summary:   "Xallet could not load the local service registry.",
			Category:  "system",
			Status:    "failed",
			Message:   err.Error(),
			Logs:      []string{err.Error()},
			UpdatedAt: now,
		}
		return app
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for _, config := range catalog {
		app.services[config.ID] = DesktopService{
			ID:        config.ID,
			Name:      config.Name,
			Summary:   config.Summary,
			Category:  categoryOr(config.Category),
			Status:    "stopped",
			Message:   "loaded from " + config.Source,
			Ports:     config.Ports,
			Targets:   publicTargets(config.Runners),
			Logs:      []string{},
			UpdatedAt: now,
		}
	}
	return app
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.startGateway()
}

func (a *App) shutdown(ctx context.Context) {
	if a.nearby != nil {
		if err := a.nearby.Close(); err != nil {
			log.Printf("xallet nearby shutdown error: %v", err)
		}
	}
	if a.controlPlane != nil {
		_ = a.controlPlane.Close()
	}
	if a.gateway == nil {
		return
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := a.gateway.Shutdown(shutdownCtx); err != nil {
		log.Printf("xallet gateway shutdown error: %v", err)
	}
}

func (a *App) StartNearbySession() (xalletruntime.NearbySession, error) {
	if a.nearby == nil {
		return xalletruntime.NearbySession{}, errors.New("nearby sharing is unavailable")
	}
	return a.nearby.Start()
}

func (a *App) StopNearbySession() error {
	if a.nearby == nil {
		return nil
	}
	return a.nearby.Close()
}

func (a *App) NearbyQRCode(address string) (string, error) {
	if !strings.HasPrefix(address, "http://") {
		return "", errors.New("invalid nearby address")
	}
	png, err := qrcode.Encode(address, qrcode.Medium, 256)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}

func (a *App) GetNearbySnapshot() xalletruntime.NearbySnapshot {
	if a.nearby == nil {
		return xalletruntime.NearbySnapshot{}
	}
	return a.nearby.Snapshot()
}

func (a *App) ApproveNearbyPeer(peerID string, approve bool) (xalletruntime.NearbyPeer, error) {
	if a.nearby == nil {
		return xalletruntime.NearbyPeer{}, errors.New("nearby sharing is unavailable")
	}
	return a.nearby.ApprovePeer(peerID, approve)
}

func (a *App) SelectNearbyFiles() ([]xalletruntime.NearbyFile, error) {
	if a.nearby == nil {
		return nil, errors.New("nearby sharing is unavailable")
	}
	paths, err := wailsruntime.OpenMultipleFilesDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Choose files to share nearby",
	})
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	return a.nearby.OfferFiles(paths)
}

func (a *App) OpenNearbyInbox() error {
	if a.inboxRoot == "" {
		return errors.New("nearby inbox is unavailable")
	}
	path := filepath.Join(a.inboxRoot, "Nearby Inbox")
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	wailsruntime.BrowserOpenURL(a.ctx, (&url.URL{Scheme: "file", Path: path}).String())
	return nil
}

func (a *App) GetHostInfo() HostInfo {
	return HostInfo{
		Name:      "Xallet Desktop",
		Platform:  goruntime.GOOS,
		Arch:      goruntime.GOARCH,
		Workspace: a.root,
	}
}

func (a *App) GetGatewayStatus() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.gatewayStatus
}

func (a *App) GetNodeIdentity() (xalletruntime.LocalNodeIdentityView, error) {
	var identity xalletruntime.LocalNodeIdentityView
	if err := a.gatewayJSON(http.MethodGet, "/api/identity", nil, &identity); err != nil {
		return xalletruntime.LocalNodeIdentityView{}, err
	}
	return identity, nil
}

func (a *App) GetNodes() ([]xalletruntime.NodeRecord, error) {
	var payload nodeListResponse
	if err := a.gatewayJSON(http.MethodGet, "/api/nodes", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Nodes, nil
}

func (a *App) CreatePairingToken(entityID string, role string) (xalletruntime.PairingToken, error) {
	entityID = strings.TrimSpace(entityID)
	if entityID == "" {
		return xalletruntime.PairingToken{}, errors.New("entity id is required")
	}
	role = strings.TrimSpace(role)
	input := xalletruntime.PairingTokenInput{
		EntityID:   entityID,
		TTLSeconds: 600,
	}
	if role != "" && role != "any" {
		for _, value := range strings.Split(role, ",") {
			if value = strings.TrimSpace(value); value != "" {
				input.AllowedRoles = append(input.AllowedRoles, xalletruntime.NodeRole(value))
			}
		}
	}
	var token xalletruntime.PairingToken
	if err := a.gatewayJSON(http.MethodPost, "/api/pairing/tokens", input, &token); err != nil {
		return xalletruntime.PairingToken{}, err
	}
	return token, nil
}

func (a *App) GetSyncEvents() ([]xalletruntime.ControlEvent, error) {
	var payload syncEventsResponse
	if err := a.gatewayJSON(http.MethodGet, "/api/sync/events?limit=100", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Events, nil
}

func (a *App) startGateway() {
	catalog, err := xalletruntime.NewCatalogFromRegistry(a.root)
	if err != nil {
		a.setGatewayStatus("failed to load gateway registry: " + err.Error())
		return
	}

	statePath := os.Getenv("XALLET_STATE_PATH")
	if statePath == "" {
		statePath = xalletruntime.DefaultStatePath(a.root)
	}
	store, err := xalletruntime.NewPersistentStore(xalletruntime.HostDesktop, catalog, statePath)
	if err != nil {
		a.setGatewayStatus("failed to load gateway state: " + err.Error())
		return
	}
	a.controlPlane = store.ControlPlane()
	if a.controlPlane != nil {
		a.controlPlane.StartWorker()
	}
	supervisor := xalletruntime.NewSupervisor(a.root, xalletruntime.HostDesktop, store, nil)
	supervisor.ReconcileProcesses()
	supervisor.StartReconciler(a.ctx, catalog, 0)
	identity, err := store.LocalIdentity()
	if err != nil {
		a.setGatewayStatus("failed to load local identity: " + err.Error())
		return
	}
	configRoot, err := os.UserConfigDir()
	if err != nil {
		configRoot = filepath.Join(a.root, ".xallet")
	} else {
		configRoot = filepath.Join(configRoot, "Xallet")
	}
	a.inboxRoot = configRoot
	a.nearby = xalletruntime.NewNearbyService(identity.NodeID, configRoot)
	server := xalletruntime.NewServer(xalletruntime.HostDesktop, catalog, store, supervisor)
	httpServer := &http.Server{
		Addr:              "127.0.0.1:8090",
		Handler:           server.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	listener, err := net.Listen("tcp", httpServer.Addr)
	if err != nil {
		a.setGatewayStatus("gateway unavailable on " + httpServer.Addr + ": " + err.Error())
		return
	}

	a.gateway = httpServer
	a.setGatewayStatus("gateway listening on http://" + httpServer.Addr)
	go func() {
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("xallet gateway server error: %v", err)
			a.setGatewayStatus("gateway failed: " + err.Error())
		}
	}()
}

func (a *App) setGatewayStatus(status string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.gatewayStatus = status
	log.Printf("xallet desktop: %s", status)
}

func (a *App) gatewayJSON(method string, path string, body any, target any) error {
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}

	req, err := http.NewRequest(method, "http://127.0.0.1:8090"+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var message bytes.Buffer
		_, _ = message.ReadFrom(res.Body)
		return fmt.Errorf("gateway returned %d: %s", res.StatusCode, strings.TrimSpace(message.String()))
	}
	if target == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(target)
}

func (a *App) GetServices() []DesktopService {
	a.mu.Lock()
	defer a.mu.Unlock()

	if catalog, err := loadRegistry(a.root); err == nil {
		a.catalog = catalog
	} else {
		now := time.Now().UTC().Format(time.RFC3339)
		return []DesktopService{{
			ID:        "registry-error",
			Name:      "Registry Error",
			Summary:   "Xallet could not refresh the local service registry.",
			Category:  "system",
			Status:    "failed",
			Message:   err.Error(),
			Logs:      []string{err.Error()},
			UpdatedAt: now,
		}}
	}

	services := make([]DesktopService, 0, len(a.catalog))
	currentIDs := map[string]bool{}
	for _, config := range a.catalog {
		currentIDs[config.ID] = true
		services = append(services, a.refreshLocked(config))
	}
	for id := range a.services {
		if !currentIDs[id] {
			delete(a.services, id)
		}
	}
	if len(services) == 0 {
		for _, service := range a.services {
			services = append(services, service)
		}
	}
	sort.Slice(services, func(i, j int) bool {
		return services[i].Name < services[j].Name
	})
	return services
}

func (a *App) RunTarget(serviceID string, targetID string) (DesktopService, error) {
	config, target, err := a.findTarget(serviceID, targetID)
	if err != nil {
		return DesktopService{}, err
	}
	if !targetSupported(target) {
		return DesktopService{}, errors.New(targetMessage(target))
	}

	a.mu.Lock()
	a.setStatusLocked(config, "running", "executing "+targetName(targetID, target))
	a.mu.Unlock()

	out, err := a.runTarget(target)

	a.mu.Lock()
	defer a.mu.Unlock()
	a.appendLogLocked(config, targetCommand(target))
	a.appendLogLocked(config, out)
	if err != nil {
		a.appendLogLocked(config, err.Error())
		return a.setStatusLocked(config, "failed", err.Error()), err
	}
	return a.setStatusLocked(config, statusAfterRun(target), "completed "+targetName(targetID, target)), nil
}

func (a *App) StopLocal(serviceID string) (DesktopService, error) {
	config, target, err := a.findTarget(serviceID, "local")
	if err != nil {
		return DesktopService{}, err
	}
	if target.Driver != "compose" {
		return DesktopService{}, fmt.Errorf("%s has no local compose runner to stop", config.Name)
	}

	args := composeArgs(target, "stop")
	out, err := a.runCommand("", "docker", args...)

	a.mu.Lock()
	defer a.mu.Unlock()
	a.appendLogLocked(config, out)
	if err != nil {
		a.appendLogLocked(config, err.Error())
		return a.setStatusLocked(config, "failed", err.Error()), err
	}
	return a.setStatusLocked(config, "stopped", "local service stopped"), nil
}

func (a *App) RefreshService(serviceID string) (DesktopService, error) {
	config, err := a.findService(serviceID)
	if err != nil {
		return DesktopService{}, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	return a.refreshLocked(config), nil
}

func (a *App) RefreshLogs(serviceID string) (DesktopService, error) {
	config, err := a.findService(serviceID)
	if err != nil {
		return DesktopService{}, err
	}

	target, ok := config.Runners["local"]
	if !ok || target.Driver != "compose" {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.ensureServiceLocked(config), nil
	}

	args := composeArgs(target, "logs", "--tail", "80")
	out, err := a.runCommand("", "docker", args...)

	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.appendLogLocked(config, err.Error())
		return a.setStatusLocked(config, "failed", err.Error()), err
	}
	state := a.ensureServiceLocked(config)
	state.Logs = splitLines(out)
	state.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	a.services[config.ID] = state
	return state, nil
}

func (a *App) refreshLocked(config serviceConfig) DesktopService {
	target, ok := config.Runners["local"]
	if !ok || target.Driver != "compose" {
		state := a.ensureServiceLocked(config)
		if config.Health.URL != "" {
			if err := checkHTTP(config.Health.URL); err == nil {
				return a.setStatusLocked(config, "running", "health check passed")
			} else if state.Status == "running" || state.Status == "starting" {
				return a.setStatusLocked(config, "starting", fmt.Sprintf("health pending: %v", err))
			}
		}
		if state.Status == "stopped" {
			state.Message = "choose a registry target to run or deploy"
			state.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			a.services[config.ID] = state
		}
		return state
	}

	args := composeArgs(target, "ps", "--status", "running", "--services")
	out, err := a.runCommand("", "docker", args...)
	if err != nil {
		return a.setStatusLocked(config, "failed", err.Error())
	}
	if anyComposeServiceIsRunning(out, target.Services) {
		message := "local container running"
		if config.Health.URL != "" {
			if err := checkHTTP(config.Health.URL); err != nil {
				return a.setStatusLocked(config, "starting", fmt.Sprintf("container running; health pending: %v", err))
			}
			message = "local container running; health check passed"
		}
		return a.setStatusLocked(config, "running", message)
	}
	return a.setStatusLocked(config, "stopped", "local container not running")
}

func (a *App) setStatusLocked(config serviceConfig, status string, message string) DesktopService {
	state := a.ensureServiceLocked(config)
	state.Status = status
	state.Message = message
	state.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	a.services[config.ID] = state
	return state
}

func (a *App) appendLogLocked(config serviceConfig, output string) {
	output = strings.TrimSpace(output)
	if output == "" {
		return
	}
	state := a.ensureServiceLocked(config)
	state.Logs = append(state.Logs, splitLines(output)...)
	if len(state.Logs) > 200 {
		state.Logs = state.Logs[len(state.Logs)-200:]
	}
	state.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	a.services[config.ID] = state
}

func (a *App) ensureServiceLocked(config serviceConfig) DesktopService {
	state, ok := a.services[config.ID]
	if !ok {
		state = DesktopService{
			ID:     config.ID,
			Status: "stopped",
			Logs:   []string{},
		}
	}
	state.Name = config.Name
	state.Summary = config.Summary
	state.Category = categoryOr(config.Category)
	state.Features = append([]string(nil), config.Features...)
	state.Ports = config.Ports
	state.Targets = publicTargets(config.Runners)
	return state
}

func (a *App) runTarget(target targetConfig) (string, error) {
	switch target.Driver {
	case "compose":
		return a.runCommand("", "docker", composeArgs(target, "up", "-d")...)
	case "process", "deploy-command", "cloudflare-worker", "vercel":
		if target.Binary == "" {
			return "", fmt.Errorf("runner %s has no binary", targetName(target.ID, target))
		}
	default:
		return "", fmt.Errorf("runner driver %s is not executable by the desktop host yet", target.Driver)
	}

	var output strings.Builder
	if target.CWD != "" {
		installOut, err := a.ensureInstall(target)
		output.WriteString(installOut)
		if err != nil {
			return output.String(), err
		}
	}

	runOut, err := a.runTargetCommand(target)
	output.WriteString(runOut)
	return output.String(), err
}

func (a *App) runCommand(cwd string, name string, args ...string) (string, error) {
	return a.runCommandWithOptions(cwd, name, args, nil, 0, false)
}

func (a *App) runTargetCommand(target targetConfig) (string, error) {
	return a.runCommandWithOptions(target.CWD, target.Binary, target.Args, target.Env, target.Timeout, target.Detached)
}

func (a *App) runCommandWithOptions(cwd string, name string, args []string, env map[string]string, timeoutSeconds int, detached bool) (string, error) {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 300
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = a.root
	if cwd != "" {
		cmd.Dir = filepath.Join(a.root, cwd)
	}
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for key, value := range env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	if detached {
		if err := cmd.Start(); err != nil {
			return output.String(), err
		}
		return fmt.Sprintf("started detached process pid=%d\n", cmd.Process.Pid), nil
	}

	err := cmd.Run()
	return output.String(), err
}

func (a *App) ensureInstall(target targetConfig) (string, error) {
	if target.Install.Binary != "" {
		return a.runCommand(target.CWD, target.Install.Binary, target.Install.Args...)
	}

	dir := filepath.Join(a.root, target.CWD)
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		return "", nil
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err == nil {
		return "", nil
	}
	return a.runCommand(target.CWD, "npm", "install")
}

func (a *App) findService(id string) (serviceConfig, error) {
	for _, config := range a.catalog {
		if config.ID == id {
			return config, nil
		}
	}
	return serviceConfig{}, fmt.Errorf("unknown service: %s", id)
}

func (a *App) findTarget(serviceID string, targetID string) (serviceConfig, targetConfig, error) {
	config, err := a.findService(serviceID)
	if err != nil {
		return serviceConfig{}, targetConfig{}, err
	}
	target, ok := config.Runners[targetID]
	if !ok {
		return serviceConfig{}, targetConfig{}, fmt.Errorf("unknown target %s for %s", targetID, serviceID)
	}
	target.ID = targetID
	return config, target, nil
}

func loadRegistry(root string) ([]serviceConfig, error) {
	matches, err := filepath.Glob(filepath.Join(root, "registry", "services", "*.xallet.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)

	catalog := make([]serviceConfig, 0, len(matches))
	for _, path := range matches {
		payload, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		var config serviceConfig
		if err := json.Unmarshal(payload, &config); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if config.ID == "" || config.Name == "" {
			return nil, fmt.Errorf("%s: registry service requires id and name", path)
		}
		if len(config.Runners) == 0 {
			return nil, fmt.Errorf("%s: registry service requires at least one runner", path)
		}
		config.Source = filepath.ToSlash(mustRel(root, path))
		catalog = append(catalog, config)
	}

	return catalog, nil
}

func publicTargets(targets map[string]targetConfig) []DesktopTarget {
	keys := make([]string, 0, len(targets))
	for key := range targets {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	result := make([]DesktopTarget, 0, len(keys))
	for _, key := range keys {
		target := targets[key]
		result = append(result, DesktopTarget{
			ID:        key,
			Name:      targetName(key, target),
			Kind:      targetKind(key, target),
			Driver:    target.Driver,
			Action:    targetAction(target),
			Command:   targetCommand(target),
			Supported: targetSupported(target),
			Message:   targetMessage(target),
		})
	}
	return result
}

func composeArgs(target targetConfig, action string, extra ...string) []string {
	args := []string{"compose"}
	for _, profile := range target.Profiles {
		args = append(args, "--profile", profile)
	}
	composeFile := target.ComposeFile
	if composeFile == "" {
		composeFile = "docker-compose.yml"
	}
	args = append(args, "-f", composeFile, action)
	args = append(args, extra...)
	args = append(args, target.Services...)
	return args
}

func targetName(id string, target targetConfig) string {
	if target.Name != "" {
		return target.Name
	}
	words := strings.Fields(strings.ReplaceAll(id, "-", " "))
	for index, word := range words {
		words[index] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

func targetKind(id string, target targetConfig) string {
	if id == "local" {
		return "local"
	}
	return id
}

func targetAction(target targetConfig) string {
	if target.Action != "" {
		return target.Action
	}
	if target.Driver == "cloudflare-worker" || target.Driver == "vercel" || target.Driver == "deploy-command" {
		return "deploy"
	}
	if target.Detached {
		return "start"
	}
	return "run"
}

func targetSupported(target targetConfig) bool {
	if target.Supported == nil {
		switch target.Driver {
		case "compose", "process", "deploy-command", "cloudflare-worker", "vercel":
			return true
		default:
			return false
		}
	}
	return *target.Supported
}

func targetMessage(target targetConfig) string {
	if target.Message != "" {
		return target.Message
	}
	if !targetSupported(target) {
		return "This runner is advertised by the registry but is not executable by the desktop host."
	}
	return "Loaded from registry"
}

func targetCommand(target targetConfig) string {
	if target.Command != "" {
		return target.Command
	}
	if target.Driver == "compose" {
		return "docker " + strings.Join(composeArgs(target, "up", "-d"), " ")
	}
	if target.Binary != "" {
		return strings.TrimSpace(target.Binary + " " + strings.Join(target.Args, " "))
	}
	return target.Driver
}

func statusAfterRun(target targetConfig) string {
	switch targetAction(target) {
	case "pull", "install", "check":
		return "stopped"
	case "start", "run":
		return "running"
	case "deploy":
		return "deployed"
	}
	if target.Driver == "compose" || targetKind(target.ID, target) == "local" || target.Detached {
		return "running"
	}
	return "deployed"
}

func categoryOr(category string) string {
	if category == "" {
		return "service"
	}
	return category
}

func findWorkspaceRoot() string {
	candidates := []string{}
	if dir, err := os.Getwd(); err == nil {
		candidates = append(candidates, dir)
	}
	if executable, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(executable))
	}
	for _, dir := range candidates {
		if root, ok := findWorkspaceRootFrom(dir); ok {
			return root
		}
	}
	return "."
}

func findWorkspaceRootFrom(dir string) (string, bool) {
	for {
		if _, err := os.Stat(filepath.Join(dir, "registry", "services")); err == nil {
			return dir, true
		}
		if _, err := os.Stat(filepath.Join(dir, "docker-compose.yml")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func splitLines(output string) []string {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(output), "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			lines = append(lines, part)
		}
	}
	return lines
}

func anyComposeServiceIsRunning(output string, services []string) bool {
	running := map[string]bool{}
	for _, line := range splitLines(output) {
		running[line] = true
	}
	for _, service := range services {
		if running[service] {
			return true
		}
	}
	return false
}

func checkHTTP(url string) error {
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return errors.New(resp.Status)
	}
	return nil
}

func mustRel(root string, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return rel
}
