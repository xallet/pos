package runtime

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type healthRunner struct {
	calls  []string
	output []byte
	err    error
}

func (r *healthRunner) Run(
	ctx context.Context,
	dir string,
	environment map[string]string,
	name string,
	args ...string,
) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return r.output, r.err
}

func TestDefaultHealthProberSupportsHTTPAndCommandChecks(t *testing.T) {
	runner := &healthRunner{}
	prober := NewDefaultHealthProber(runner)
	prober.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "http://localhost:9876/healthz" {
			return nil, errors.New("unexpected health URL")
		}
		return &http.Response{
			StatusCode: http.StatusNoContent,
			Body:       io.NopCloser(strings.NewReader("")),
			Header:     make(http.Header),
		}, nil
	})

	result := prober.Probe(context.Background(), t.TempDir(), Manifest{
		Health: &HealthCheck{
			URL:     "http://localhost:9876/healthz",
			Command: "example-health --check",
		},
	}, &Driver{Environment: map[string]string{"HEALTH_MODE": "test"}})
	if !result.Configured || !result.Healthy {
		t.Fatalf("expected healthy combined probe, got %+v", result)
	}
	if len(runner.calls) != 1 || runner.calls[0] != "example-health --check" {
		t.Fatalf("unexpected health command calls: %v", runner.calls)
	}
}

func TestDefaultHealthProberReportsUnhealthyHTTPStatus(t *testing.T) {
	prober := NewDefaultHealthProber(&healthRunner{})
	prober.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable,
			Body:       io.NopCloser(strings.NewReader("")),
			Header:     make(http.Header),
		}, nil
	})
	result := prober.Probe(context.Background(), ".", Manifest{
		Health: &HealthCheck{URL: "http://localhost/health"},
	}, nil)
	if result.Healthy || !strings.Contains(result.Message, "503") {
		t.Fatalf("expected unhealthy 503 result, got %+v", result)
	}
}

func TestDefaultHealthProberDoesNotExposeShellOutput(t *testing.T) {
	prober := NewDefaultHealthProber(&healthRunner{
		output: []byte("private token and /Users/example/project"),
		err:    errors.New("command failed with private details"),
	})
	result := prober.Probe(context.Background(), ".", Manifest{
		Health: &HealthCheck{Command: "health-check --ready"},
	}, nil)
	if result.Healthy || result.Message != "shell command probe failed" {
		t.Fatalf("expected generic shell failure, got %+v", result)
	}
	if strings.Contains(result.Message, "private") || strings.Contains(result.Message, "/Users/example") {
		t.Fatalf("shell output leaked into health result: %q", result.Message)
	}
}
