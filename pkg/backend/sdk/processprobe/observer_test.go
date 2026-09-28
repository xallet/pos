package processprobe

import (
	"context"
	"strings"
	"testing"
)

type fakeRunner struct{}

func (fakeRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("1\n20\nnot-a-pid\n"), nil
}

func TestObserveReturnsOnlyProcessCount(t *testing.T) {
	value := New(Config{Runner: fakeRunner{}, OS: "darwin"}).Observe(context.Background())
	if value.Status != "complete" || value.Count != 2 || !value.OK || value.Error != "" {
		t.Fatalf("unexpected process observation: %+v", value)
	}
}

type windowsCountRunner struct {
	command string
	args    []string
}

func (r *windowsCountRunner) Run(_ context.Context, command string, args ...string) ([]byte, error) {
	r.command, r.args = command, append([]string(nil), args...)
	return []byte("42\r\n"), nil
}

func TestObserveReturnsOnlyWindowsProcessCount(t *testing.T) {
	runner := &windowsCountRunner{}
	value := New(Config{Runner: runner, OS: "windows"}).Observe(context.Background())
	if value.Status != "complete" || value.Count != 42 || runner.command != "powershell.exe" {
		t.Fatalf("unexpected Windows process observation: %+v", value)
	}
	joined := strings.Join(runner.args, " ")
	if !strings.Contains(joined, "Measure-Object") || strings.Contains(joined, "Select-Object") {
		t.Fatalf("Windows probe must aggregate before returning output: %q", joined)
	}
}

type invalidWindowsCountRunner struct{}

func (invalidWindowsCountRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("process listing"), nil
}

func TestObserveRejectsNonAggregateWindowsOutput(t *testing.T) {
	value := New(Config{Runner: invalidWindowsCountRunner{}, OS: "windows"}).Observe(context.Background())
	if value.Status != "unavailable" || value.Count != 0 || value.Error == "" {
		t.Fatalf("unexpected invalid Windows observation: %+v", value)
	}
}
