package shellprobe

import (
	"context"
	"errors"
	"testing"

	shellprotocol "github.com/akive/xallet/backend/protocol/shell"
)

type fakeRunner struct{ err error }

func (f fakeRunner) Run(context.Context, string, map[string]string, string, ...string) error {
	return f.err
}

func TestObserveReturnsGenericFailure(t *testing.T) {
	value, err := New(Config{Runner: fakeRunner{err: errors.New("private output")}}).Observe(context.Background(), shellprotocol.NewRequest("shell-1", ".", "health-check"), map[string]string{"TOKEN": "secret"})
	if err != nil || value.Healthy || value.Message != "shell command probe failed" {
		t.Fatalf("value=%+v err=%v", value, err)
	}
}
