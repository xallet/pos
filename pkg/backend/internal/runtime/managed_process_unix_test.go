//go:build !windows

package runtime

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

func TestExecProcessManagerStartsAndStopsWithoutBlocking(t *testing.T) {
	if os.Getenv("XALLET_MANAGED_PROCESS_HELPER") == "1" {
		_, _ = io.WriteString(os.Stdout, "ready\n")
		for {
			time.Sleep(time.Second)
		}
	}

	manager := ExecProcessManager{}
	startedAt := time.Now()
	process, err := manager.Start(ManagedProcessSpec{
		Directory: t.TempDir(),
		Command:   os.Args[0],
		Args:      []string{"-test.run=TestExecProcessManagerStartsAndStopsWithoutBlocking"},
		Environment: map[string]string{
			"XALLET_MANAGED_PROCESS_HELPER": "1",
		},
	})
	if err != nil {
		t.Fatalf("start process: %v", err)
	}
	if time.Since(startedAt) > time.Second {
		t.Fatal("managed process start blocked on the child lifecycle")
	}
	if !process.Alive() {
		t.Fatal("managed process was not alive after start")
	}

	waited := make(chan error, 1)
	go func() { waited <- process.Wait() }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := process.Stop(ctx, time.Second); err != nil {
		t.Fatalf("stop process: %v", err)
	}
	select {
	case <-waited:
	case <-ctx.Done():
		t.Fatal("managed process did not exit after stop")
	}
}
