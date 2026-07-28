package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

type ManagedProcessSpec struct {
	Directory   string
	Command     string
	Args        []string
	Environment map[string]string
	Stdout      io.Writer
	Stderr      io.Writer
}

type ManagedProcess interface {
	PID() int
	Identity() string
	Alive() bool
	Wait() error
	Stop(context.Context, time.Duration) error
}

type ProcessManager interface {
	Start(ManagedProcessSpec) (ManagedProcess, error)
	Find(int, string) (ManagedProcess, error)
}

type ExecProcessManager struct{}

func (ExecProcessManager) Start(spec ManagedProcessSpec) (ManagedProcess, error) {
	if strings.TrimSpace(spec.Command) == "" {
		return nil, errors.New("process command is required")
	}
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir = spec.Directory
	cmd.Env = mergedEnvironment(spec.Environment)
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	configureManagedCommand(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	identity, err := managedProcessIdentity(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("read managed process identity: %w", err)
	}
	return &execManagedProcess{process: cmd.Process, cmd: cmd, identity: identity}, nil
}

func (ExecProcessManager) Find(pid int, expectedIdentity string) (ManagedProcess, error) {
	if pid <= 0 {
		return nil, fmt.Errorf("invalid managed process pid %d", pid)
	}
	if expectedIdentity == "" {
		return nil, errors.New("managed process identity is required")
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return nil, err
	}
	identity, err := managedProcessIdentity(pid)
	if err != nil {
		return nil, err
	}
	if identity != expectedIdentity {
		return nil, errors.New("managed process identity does not match persisted state")
	}
	return &execManagedProcess{process: process, identity: identity}, nil
}

type execManagedProcess struct {
	process  *os.Process
	cmd      *exec.Cmd
	identity string
}

func (p *execManagedProcess) Identity() string {
	if p == nil {
		return ""
	}
	return p.identity
}

func (p *execManagedProcess) PID() int {
	if p == nil || p.process == nil {
		return 0
	}
	return p.process.Pid
}

func (p *execManagedProcess) Alive() bool {
	return p != nil && p.process != nil && managedProcessAlive(p.process.Pid)
}

func (p *execManagedProcess) Wait() error {
	if p == nil || p.cmd == nil {
		return errors.New("cannot wait for a process recovered after restart")
	}
	return p.cmd.Wait()
}

func (p *execManagedProcess) Stop(ctx context.Context, timeout time.Duration) error {
	if p == nil || p.process == nil {
		return errors.New("managed process is unavailable")
	}
	return stopManagedProcess(ctx, p.process.Pid, timeout)
}

func mergedEnvironment(overrides map[string]string) []string {
	values := make(map[string]string)
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values[key] = value
		}
	}
	for key, value := range overrides {
		values[key] = value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	environment := make([]string, 0, len(keys))
	for _, key := range keys {
		environment = append(environment, key+"="+values[key])
	}
	return environment
}

type processLogWriter struct {
	mu         sync.Mutex
	store      *Store
	workloadID string
	stream     string
	pending    []byte
}

func newProcessLogWriter(store *Store, workloadID, stream string) *processLogWriter {
	return &processLogWriter{store: store, workloadID: workloadID, stream: stream}
}

func (w *processLogWriter) Write(payload []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = append(w.pending, payload...)
	for {
		index := bytes.IndexByte(w.pending, '\n')
		if index < 0 {
			break
		}
		w.append(w.pending[:index])
		w.pending = w.pending[index+1:]
	}
	if len(w.pending) > 64*1024 {
		w.append(w.pending)
		w.pending = nil
	}
	return len(payload), nil
}

func (w *processLogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) > 0 {
		w.append(w.pending)
		w.pending = nil
	}
}

func (w *processLogWriter) append(line []byte) {
	text := strings.TrimSuffix(string(line), "\r")
	if text != "" {
		w.store.AppendLog(w.workloadID, "[%s] %s", w.stream, text)
	}
}

func managedProcessExitCode(err error) *int {
	if err == nil {
		value := 0
		return &value
	}
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		value := exitError.ExitCode()
		return &value
	}
	return nil
}
