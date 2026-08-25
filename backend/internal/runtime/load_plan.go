package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

// LoadKind describes what a load reconciles. It is intentionally broader than
// a service process: a load may install prerequisites, request permissions,
// configure a host, or supervise a long-running load.
type LoadKind string

const (
	LoadKindService    LoadKind = "service"
	LoadKindTaskPlan   LoadKind = "task-plan"
	LoadKindCapability LoadKind = "capability"
)

type LoadTaskAction string

const (
	LoadTaskDetectBinary      LoadTaskAction = "detect-binary"
	LoadTaskInstallPackage    LoadTaskAction = "install-package"
	LoadTaskRequestPermission LoadTaskAction = "request-permission"
	LoadTaskConfigure         LoadTaskAction = "configure"
	LoadTaskVerify            LoadTaskAction = "verify"
	LoadTaskStartService      LoadTaskAction = "start-service"
	LoadTaskStopService       LoadTaskAction = "stop-service"
	LoadTaskShellScript       LoadTaskAction = "shell"
)

type LoadTaskShell string

const (
	LoadShellAuto       LoadTaskShell = "auto"
	LoadShellSH         LoadTaskShell = "sh"
	LoadShellBash       LoadTaskShell = "bash"
	LoadShellZsh        LoadTaskShell = "zsh"
	LoadShellPowerShell LoadTaskShell = "powershell"
	LoadShellCMD        LoadTaskShell = "cmd"
)

type LoadScriptVariant struct {
	Shell  LoadTaskShell `json:"shell"`
	Script string        `json:"script"`
}

func cloneLoadScriptVariants(values map[string]LoadScriptVariant) map[string]LoadScriptVariant {
	if values == nil {
		return nil
	}
	clone := make(map[string]LoadScriptVariant, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

type LoadTaskStatus string

const (
	LoadTaskPending            LoadTaskStatus = "pending"
	LoadTaskRunning            LoadTaskStatus = "running"
	LoadTaskReady              LoadTaskStatus = "ready"
	LoadTaskApprovalRequired   LoadTaskStatus = "approval_required"
	LoadTaskPermissionRequired LoadTaskStatus = "permission_required"
	LoadTaskBlocked            LoadTaskStatus = "blocked"
	LoadTaskFailed             LoadTaskStatus = "failed"
)

type LoadTask struct {
	ID         string                       `json:"id"`
	Action     LoadTaskAction               `json:"action"`
	DependsOn  []string                     `json:"dependsOn,omitempty"`
	Binary     string                       `json:"binary,omitempty"`
	Package    string                       `json:"package,omitempty"`
	Permission string                       `json:"permission,omitempty"`
	Capability string                       `json:"capability,omitempty"`
	Command    []string                     `json:"command,omitempty"`
	Run        map[string]LoadScriptVariant `json:"run,omitempty"`
	Approval   string                       `json:"approval,omitempty"`
	Platform   []string                     `json:"platform,omitempty"`
	Status     LoadTaskStatus               `json:"status,omitempty"`
	Message    string                       `json:"message,omitempty"`
	ObservedAt *time.Time                   `json:"observedAt,omitempty"`
}

type LoadPlan struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Kind         LoadKind   `json:"kind"`
	Desired      string     `json:"desired"`
	Capabilities []string   `json:"capabilities,omitempty"`
	Tasks        []LoadTask `json:"tasks"`
}

type LoadPlanState struct {
	Plan       LoadPlan       `json:"plan"`
	Status     LoadTaskStatus `json:"status"`
	Message    string         `json:"message,omitempty"`
	ObservedAt time.Time      `json:"observedAt"`
}

func displayRecordingLoadPlan() LoadPlan {
	return LoadPlan{
		ID: "display-recording", Name: "Display recording", Kind: LoadKindCapability,
		Desired: "ready", Capabilities: []string{"display.recording.mp4", "display.recording.webm"},
		Tasks: []LoadTask{
			{ID: "detect-ffmpeg", Action: LoadTaskDetectBinary, Binary: "ffmpeg"},
			{ID: "install-ffmpeg", Action: LoadTaskInstallPackage, Package: "ffmpeg", Binary: "ffmpeg", DependsOn: []string{"detect-ffmpeg"}, Approval: "required"},
			{ID: "verify-recording", Action: LoadTaskVerify, Capability: "display.recording", DependsOn: []string{"install-ffmpeg"}},
		},
	}
}

type LoadTaskAdapter interface {
	Execute(context.Context, LoadTask) (LoadTaskResult, error)
}

type LoadTaskResult struct {
	Status  LoadTaskStatus
	Message string
}

func currentHostPlatform() string {
	if runtime.GOOS == "windows" {
		return "windows"
	}
	if runtime.GOOS == "linux" && (os.Getenv("WSL_INTEROP") != "" || os.Getenv("WSL_DISTRO_NAME") != "") {
		return "wsl"
	}
	return runtime.GOOS
}

func selectLoadScript(task LoadTask, platform string) (LoadScriptVariant, bool) {
	if variant, ok := task.Run[platform]; ok {
		return variant, true
	}
	if variant, ok := task.Run[runtime.GOOS]; ok {
		return variant, true
	}
	variant, ok := task.Run["default"]
	return variant, ok
}

type shellCommandRunner func(context.Context, LoadTaskShell, string) ([]byte, error)

func runLoadScript(ctx context.Context, shell LoadTaskShell, script string) ([]byte, error) {
	commandName, args, err := loadShellCommand(shell, script)
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, commandName, args...)
	return command.CombinedOutput()
}

func loadShellCommand(shell LoadTaskShell, script string) (string, []string, error) {
	if shell == LoadShellAuto || shell == "" {
		if currentHostPlatform() == "windows" {
			shell = LoadShellPowerShell
		} else {
			shell = LoadShellBash
		}
	}
	switch shell {
	case LoadShellSH:
		return "sh", []string{"-eu", "-c", script}, nil
	case LoadShellBash:
		return "bash", []string{"-euo", "pipefail", "-c", script}, nil
	case LoadShellZsh:
		return "zsh", []string{"-eu", "-c", script}, nil
	case LoadShellPowerShell:
		binary := "pwsh"
		if currentHostPlatform() == "windows" {
			binary = "powershell"
		}
		return binary, []string{"-NoProfile", "-NonInteractive", "-Command", script}, nil
	case LoadShellCMD:
		return "cmd.exe", []string{"/d", "/s", "/c", script}, nil
	default:
		return "", nil, fmt.Errorf("unsupported load shell %q", shell)
	}
}

// ScriptLoadTaskAdapter executes only declarative shell tasks. Privileged or
// approval-marked tasks stop at an approval gate and are not executed.
type ScriptLoadTaskAdapter struct {
	Platform string
	Run      shellCommandRunner
}

func (a ScriptLoadTaskAdapter) Execute(ctx context.Context, task LoadTask) (LoadTaskResult, error) {
	if task.Action != LoadTaskShellScript {
		return LoadTaskResult{Status: LoadTaskBlocked, Message: fmt.Sprintf("script adapter cannot execute %s", task.Action)}, nil
	}
	if task.Approval == "required" {
		return LoadTaskResult{Status: LoadTaskApprovalRequired, Message: "script execution requires explicit approval"}, nil
	}
	platform := a.Platform
	if platform == "" {
		platform = currentHostPlatform()
	}
	variant, ok := selectLoadScript(task, platform)
	if !ok || strings.TrimSpace(variant.Script) == "" {
		return LoadTaskResult{Status: LoadTaskBlocked, Message: fmt.Sprintf("no script variant is available for %s", platform)}, nil
	}
	runner := a.Run
	if runner == nil {
		runner = runLoadScript
	}
	output, err := runner(ctx, variant.Shell, variant.Script)
	message := strings.TrimSpace(string(output))
	if len(message) > 4096 {
		message = message[len(message)-4096:]
	}
	if err != nil {
		return LoadTaskResult{Status: LoadTaskFailed, Message: message + ": " + err.Error()}, nil
	}
	return LoadTaskResult{Status: LoadTaskReady, Message: message}, nil
}

func (p LoadPlan) Validate() error {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("load plan requires id and name")
	}
	switch p.Kind {
	case LoadKindService, LoadKindTaskPlan, LoadKindCapability:
	default:
		return fmt.Errorf("unsupported load plan kind %q", p.Kind)
	}
	if len(p.Tasks) == 0 {
		return fmt.Errorf("load plan %s requires tasks", p.ID)
	}
	ids := make(map[string]bool, len(p.Tasks))
	for _, task := range p.Tasks {
		if strings.TrimSpace(task.ID) == "" {
			return fmt.Errorf("load plan %s contains a task without an id", p.ID)
		}
		if ids[task.ID] {
			return fmt.Errorf("load plan %s contains duplicate task %s", p.ID, task.ID)
		}
		ids[task.ID] = true
		switch task.Action {
		case LoadTaskDetectBinary, LoadTaskInstallPackage, LoadTaskRequestPermission,
			LoadTaskConfigure, LoadTaskVerify, LoadTaskStartService, LoadTaskStopService, LoadTaskShellScript:
		default:
			return fmt.Errorf("load plan %s task %s has unsupported action %q", p.ID, task.ID, task.Action)
		}
	}
	for _, task := range p.Tasks {
		for _, dependency := range task.DependsOn {
			if !ids[dependency] {
				return fmt.Errorf("load plan %s task %s depends on unknown task %s", p.ID, task.ID, dependency)
			}
			if dependency == task.ID {
				return fmt.Errorf("load plan %s task %s depends on itself", p.ID, task.ID)
			}
		}
	}
	return nil
}

func (p LoadPlan) OrderedTasks() ([]LoadTask, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	byID := make(map[string]LoadTask, len(p.Tasks))
	for _, task := range p.Tasks {
		byID[task.ID] = task
	}
	ordered := make([]LoadTask, 0, len(p.Tasks))
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visited[id] {
			return nil
		}
		if visiting[id] {
			return fmt.Errorf("load plan %s contains a task dependency cycle", p.ID)
		}
		visiting[id] = true
		for _, dependency := range byID[id].DependsOn {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		visiting[id] = false
		visited[id] = true
		ordered = append(ordered, byID[id])
		return nil
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

func ReconcileLoadPlan(ctx context.Context, plan LoadPlan, adapter LoadTaskAdapter) (LoadPlanState, error) {
	ordered, err := plan.OrderedTasks()
	if err != nil {
		return LoadPlanState{}, err
	}
	if adapter == nil {
		return LoadPlanState{}, fmt.Errorf("load plan %s requires a task adapter", plan.ID)
	}
	for index := range ordered {
		if ordered[index].Status == LoadTaskReady {
			continue
		}
		result, err := adapter.Execute(ctx, ordered[index])
		if err != nil {
			ordered[index].Status = LoadTaskFailed
			ordered[index].Message = err.Error()
			plan.Tasks = ordered
			return LoadPlanState{Plan: plan, Status: LoadTaskFailed, Message: err.Error(), ObservedAt: time.Now().UTC()}, err
		}
		ordered[index].Status = result.Status
		ordered[index].Message = result.Message
		if result.Status != LoadTaskReady {
			plan.Tasks = ordered
			return LoadPlanState{Plan: plan, Status: result.Status, Message: result.Message, ObservedAt: time.Now().UTC()}, nil
		}
	}
	plan.Tasks = ordered
	return LoadPlanState{Plan: plan, Status: LoadTaskReady, Message: "load plan is ready", ObservedAt: time.Now().UTC()}, nil
}
