package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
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
	client *http.Client
	runner Runner
}

func NewDefaultHealthProber(runner Runner) *DefaultHealthProber {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &DefaultHealthProber{
		client: &http.Client{Timeout: 3 * time.Second},
		runner: runner,
	}
}

func (p *DefaultHealthProber) Probe(
	ctx context.Context,
	root string,
	workload Manifest,
	driver *Driver,
) HealthProbeResult {
	health := workload.Health
	if health == nil || (strings.TrimSpace(health.URL) == "" && strings.TrimSpace(health.Command) == "") {
		return HealthProbeResult{Configured: false, Healthy: true, Message: "no health probe configured"}
	}
	if health.URL != "" {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, health.URL, nil)
		if err != nil {
			return unhealthyProbe("invalid health URL", err)
		}
		response, err := p.client.Do(request)
		if err != nil {
			return unhealthyProbe("HTTP health probe failed", err)
		}
		_ = response.Body.Close()
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusBadRequest {
			return HealthProbeResult{
				Configured: true,
				Healthy:    false,
				Message:    fmt.Sprintf("HTTP health probe returned %d", response.StatusCode),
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
		output, err := p.runner.Run(ctx, directory, environment, fields[0], fields[1:]...)
		if err != nil {
			message := strings.TrimSpace(string(output))
			if message == "" {
				message = err.Error()
			}
			return HealthProbeResult{Configured: true, Healthy: false, Message: "command health probe failed: " + message}
		}
	}
	return HealthProbeResult{Configured: true, Healthy: true, Message: "health probe passed"}
}

func unhealthyProbe(message string, err error) HealthProbeResult {
	if err == nil {
		err = errors.New("unknown error")
	}
	return HealthProbeResult{Configured: true, Healthy: false, Message: message + ": " + err.Error()}
}
