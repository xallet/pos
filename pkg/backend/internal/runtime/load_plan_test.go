package runtime

import (
	"context"
	"strings"
	"testing"
)

type loadPlanTestAdapter struct{ calls []string }

func (a *loadPlanTestAdapter) Execute(_ context.Context, task LoadTask) (LoadTaskResult, error) {
	a.calls = append(a.calls, task.ID)
	return LoadTaskResult{Status: LoadTaskReady, Message: "ready"}, nil
}

func TestLoadPlanOrdersDependenciesAndReconciles(t *testing.T) {
	plan := LoadPlan{
		ID: "display-recording", Name: "Display recording", Kind: LoadKindCapability,
		Tasks: []LoadTask{
			{ID: "verify", Action: LoadTaskVerify, DependsOn: []string{"install"}},
			{ID: "install", Action: LoadTaskInstallPackage, DependsOn: []string{"detect"}},
			{ID: "detect", Action: LoadTaskDetectBinary},
		},
	}
	adapter := &loadPlanTestAdapter{}
	state, err := ReconcileLoadPlan(context.Background(), plan, adapter)
	if err != nil || state.Status != LoadTaskReady {
		t.Fatalf("state = %#v, err = %v", state, err)
	}
	if strings.Join(adapter.calls, ",") != "detect,install,verify" {
		t.Fatalf("calls = %v", adapter.calls)
	}
}

func TestLoadPlanRejectsDependencyCycle(t *testing.T) {
	_, err := (LoadPlan{ID: "cycle", Name: "Cycle", Kind: LoadKindTaskPlan, Tasks: []LoadTask{
		{ID: "a", Action: LoadTaskConfigure, DependsOn: []string{"b"}},
		{ID: "b", Action: LoadTaskConfigure, DependsOn: []string{"a"}},
	}}).OrderedTasks()
	if err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("error = %v", err)
	}
}

func TestDisplayRecordingLoadPlanIsDeclarative(t *testing.T) {
	plan := displayRecordingLoadPlan()
	if err := plan.Validate(); err != nil {
		t.Fatal(err)
	}
	if plan.Kind != LoadKindCapability || len(plan.Tasks) != 3 || plan.Tasks[1].Approval != "required" {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestScriptLoadTaskAdapterSelectsPlatformVariant(t *testing.T) {
	var shell LoadTaskShell
	var script string
	adapter := ScriptLoadTaskAdapter{
		Platform: "windows",
		Run: func(_ context.Context, gotShell LoadTaskShell, gotScript string) ([]byte, error) {
			shell, script = gotShell, gotScript
			return []byte("installed"), nil
		},
	}
	result, err := adapter.Execute(context.Background(), LoadTask{
		ID: "install", Action: LoadTaskShellScript,
		Run: map[string]LoadScriptVariant{
			"linux":   {Shell: LoadShellBash, Script: "apt install ffmpeg"},
			"windows": {Shell: LoadShellPowerShell, Script: "winget install ffmpeg"},
		},
	})
	if err != nil || result.Status != LoadTaskReady || shell != LoadShellPowerShell || script != "winget install ffmpeg" {
		t.Fatalf("result=%#v shell=%q script=%q err=%v", result, shell, script, err)
	}
}

func TestScriptLoadTaskAdapterSupportsWindowsCMD(t *testing.T) {
	var shell LoadTaskShell
	adapter := ScriptLoadTaskAdapter{
		Platform: "windows",
		Run: func(_ context.Context, gotShell LoadTaskShell, _ string) ([]byte, error) {
			shell = gotShell
			return []byte("installed"), nil
		},
	}
	result, err := adapter.Execute(context.Background(), LoadTask{
		ID: "install", Action: LoadTaskShellScript,
		Run: map[string]LoadScriptVariant{"windows": {Shell: LoadShellCMD, Script: "winget install OpenJS.NodeJS"}},
	})
	if err != nil || result.Status != LoadTaskReady || shell != LoadShellCMD {
		t.Fatalf("result=%#v shell=%q err=%v", result, shell, err)
	}
}

func TestScriptLoadTaskAdapterHonorsApproval(t *testing.T) {
	called := false
	result, err := (ScriptLoadTaskAdapter{Run: func(context.Context, LoadTaskShell, string) ([]byte, error) {
		called = true
		return nil, nil
	}}).Execute(context.Background(), LoadTask{Action: LoadTaskShellScript, Approval: "required", Run: map[string]LoadScriptVariant{
		"default": {Shell: LoadShellBash, Script: "sudo apt install ffmpeg"},
	}})
	if err != nil || result.Status != LoadTaskApprovalRequired || called {
		t.Fatalf("result=%#v called=%t err=%v", result, called, err)
	}
}
