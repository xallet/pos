package processprobe

import (
	"context"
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

func TestObserveMarksWindowsUnsupported(t *testing.T) {
	value := New(Config{Runner: fakeRunner{}, OS: "windows"}).Observe(context.Background())
	if value.Status != "unsupported" || value.Count != 0 {
		t.Fatalf("unexpected Windows process observation: %+v", value)
	}
}
