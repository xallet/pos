package runtime

import (
	"context"
	"testing"
)

func TestHostLoadTaskAdapterPermissionOnboarding(t *testing.T) {
	original := hostPermissionOpener
	called := ""
	hostPermissionOpener = func(_ context.Context, permission string) (string, error) {
		called = permission
		return " (test settings)", nil
	}
	t.Cleanup(func() { hostPermissionOpener = original })

	result, err := (hostLoadTaskAdapter{}).Execute(context.Background(), LoadTask{
		Action: LoadTaskRequestPermission, Permission: "macos.screen-recording",
	})
	if err != nil || result.Status != LoadTaskPermissionRequired || called != "macos.screen-recording" {
		t.Fatalf("result=%#v called=%q err=%v", result, called, err)
	}
}

func TestHostLoadTaskAdapterPermissionRequiresApproval(t *testing.T) {
	called := false
	original := hostPermissionOpener
	hostPermissionOpener = func(context.Context, string) (string, error) { called = true; return "", nil }
	t.Cleanup(func() { hostPermissionOpener = original })

	result, err := (hostLoadTaskAdapter{}).Execute(context.Background(), LoadTask{
		Action: LoadTaskRequestPermission, Permission: "host.elevation", Approval: "required",
	})
	if err != nil || result.Status != LoadTaskApprovalRequired || called {
		t.Fatalf("result=%#v called=%t err=%v", result, called, err)
	}
}

func TestHostLoadTaskAdapterUsesDisplayOrganizerForPermission(t *testing.T) {
	called := ""
	taskAdapter := hostLoadTaskAdapter{Permission: func(_ context.Context, permission string) (string, error) {
		called = permission
		return " (Organizer)", nil
	}}
	result, err := taskAdapter.Execute(context.Background(), LoadTask{
		Action: LoadTaskRequestPermission, Permission: "windows.screen-capture",
	})
	if err != nil || result.Status != LoadTaskPermissionRequired || called != "windows.screen-capture" || result.Message != "permission onboarding opened (Organizer)" {
		t.Fatalf("unexpected Organizer permission result=%+v called=%q err=%v", result, called, err)
	}
}
