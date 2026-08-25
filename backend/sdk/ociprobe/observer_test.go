package ociprobe

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeRunner struct {
	results map[string]struct {
		output string
		err    error
	}
}

func (f fakeRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	key := binary + " " + strings.Join(args, " ")
	result, ok := f.results[key]
	if !ok {
		return nil, errors.New("unexpected probe command: " + key)
	}
	return []byte(result.output), result.err
}

func TestObserveDockerNormalizesEngineFacts(t *testing.T) {
	value := New(Config{Runner: fakeRunner{results: map[string]struct {
		output string
		err    error
	}{
		"docker version --format {{.Server.Version}}": {output: "28.3.0\n"},
		"docker info --format {{json .}}":             {output: `{"OSType":"linux","Architecture":"aarch64","SecurityOptions":["name=rootless"]}`},
	}}}).Observe(context.Background(), "docker", "docker")
	if !value.Available || value.Version != "28.3.0" || value.Platform != "linux/arm64" || !value.Rootless {
		t.Fatalf("unexpected engine observation: %+v", value)
	}
}

func TestObserveRedactsEngineCommandDetails(t *testing.T) {
	value := New(Config{Runner: fakeRunner{results: map[string]struct {
		output string
		err    error
	}{
		"podman info --format json": {output: "Cannot connect to Podman at tcp://127.0.0.1:57266 from /Users/example/.config/containers", err: errors.New("exit status 125")},
	}}}).Observe(context.Background(), "podman", "podman")
	if value.Error != "runtime connection is unavailable" || strings.Contains(value.Error, "127.0.0.1") {
		t.Fatalf("unexpected redacted error: %+v", value)
	}
}
