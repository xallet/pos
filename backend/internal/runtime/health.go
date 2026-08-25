package runtime

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	networkprotocol "github.com/akive/xallet/backend/protocol/network"
	shellprotocol "github.com/akive/xallet/backend/protocol/shell"
	"github.com/akive/xallet/backend/sdk/networkprobe"
	"github.com/akive/xallet/backend/sdk/shellprobe"
)

type HealthProbeResult struct {
	Configured bool
	Healthy    bool
	Message    string
}

type HealthProber interface {
	Probe(context.Context, string, Manifest, *Driver) HealthProbeResult
}

type DefaultHealthProber struct {
	client               *http.Client
	networkFallback      networkprobe.Probe
	shellFallback        shellprobe.Probe
	runner               Runner
	network              NetworkProbeAdapter
	shell                ShellProbeAdapter
	allowNetworkFallback bool
	allowShellFallback   bool
}

func NewDefaultHealthProber(runner Runner) *DefaultHealthProber {
	if runner == nil {
		runner = ExecRunner{}
	}
	client := &http.Client{Timeout: 3 * time.Second}
	return &DefaultHealthProber{
		client:               client,
		networkFallback:      networkprobe.New(networkprobe.Config{Client: networkprobe.NativeHTTPClient{Client: client}}),
		shellFallback:        shellprobe.New(shellprobe.Config{Runner: runtimeShellCommandRunner{runner: runner}}),
		runner:               runner,
		allowNetworkFallback: true,
		allowShellFallback:   true,
	}
}

func (p *DefaultHealthProber) SetNetworkProbeAdapter(adapter NetworkProbeAdapter) {
	if p == nil {
		return
	}
	p.network = adapter
}

func (p *DefaultHealthProber) SetShellProbeAdapter(adapter ShellProbeAdapter) {
	if p == nil {
		return
	}
	p.shell = adapter
}

func (p *DefaultHealthProber) SetShellFallback(enabled bool) {
	if p == nil {
		return
	}
	p.allowShellFallback = enabled
}

func (p *DefaultHealthProber) SetNetworkFallback(enabled bool) {
	if p == nil {
		return
	}
	p.allowNetworkFallback = enabled
}

func (p *DefaultHealthProber) Probe(
	ctx context.Context,
	root string,
	load Manifest,
	driver *Driver,
) HealthProbeResult {
	health := load.Health
	if health == nil || (strings.TrimSpace(health.URL) == "" && strings.TrimSpace(health.Command) == "") {
		return HealthProbeResult{Configured: false, Healthy: true, Message: "no health probe configured"}
	}
	if health.URL != "" {
		if p.network != nil {
			result := p.network.ProbeURL(ctx, health.URL, load)
			if !result.Healthy {
				return result
			}
		} else if !p.allowNetworkFallback {
			return HealthProbeResult{Configured: true, Healthy: false, Message: "network health probing is not provided by the active composition"}
		} else {
			request := networkprotocol.NewRequest("health:"+firstNonEmpty(load.ID, health.URL), health.URL)
			response, err := p.networkFallback.Observe(ctx, request)
			if err != nil {
				return unhealthyProbe("invalid health URL", err)
			}
			if !response.Healthy {
				return HealthProbeResult{Configured: true, Healthy: false, Message: response.Message}
			}
		}
	}
	if health.Command != "" {
		fields := strings.Fields(health.Command)
		if len(fields) == 0 {
			return HealthProbeResult{Configured: true, Healthy: false, Message: "health command is empty"}
		}
		directory := root
		environment := map[string]string(nil)
		if driver != nil {
			if driver.CWD != "" {
				directory = filepath.Join(root, driver.CWD)
			}
			environment = driver.Environment
		}
		if p.shell != nil {
			return p.shell.ProbeCommand(ctx, root, load, driver, fields[0], fields[1:])
		}
		if !p.allowShellFallback {
			return HealthProbeResult{Configured: true, Healthy: false, Message: "shell health probing is not provided by the active composition"}
		}
		request := shellprotocol.NewRequest("health:"+firstNonEmpty(load.ID, health.Command), directory, fields[0], fields[1:]...)
		response, err := p.shellFallback.Observe(ctx, request, environment)
		if err != nil {
			return unhealthyProbe("invalid health command", err)
		}
		if !response.Healthy {
			return HealthProbeResult{Configured: true, Healthy: false, Message: response.Message}
		}
	}
	return HealthProbeResult{Configured: true, Healthy: true, Message: "health probe passed"}
}

type runtimeShellCommandRunner struct{ runner Runner }

func (r runtimeShellCommandRunner) Run(ctx context.Context, directory string, environment map[string]string, command string, args ...string) error {
	_, err := r.runner.Run(ctx, directory, environment, command, args...)
	return err
}

func unhealthyProbe(message string, err error) HealthProbeResult {
	if err == nil {
		err = errors.New("unknown error")
	}
	return HealthProbeResult{Configured: true, Healthy: false, Message: message + ": " + err.Error()}
}
