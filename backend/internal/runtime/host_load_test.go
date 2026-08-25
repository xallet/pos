package runtime

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestInspectHostLoadReady(t *testing.T) {
	original := hostLoadLookPath
	hostLoadLookPath = func(string) (string, error) { return "/opt/homebrew/bin/ffmpeg", nil }
	t.Cleanup(func() { hostLoadLookPath = original })

	load, err := inspectHostLoad(context.Background(), "ffmpeg", time.Unix(10, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if load.Status != HostLoadReady || load.Path == "" || load.Capabilities[0] != "display.recording.mp4" {
		t.Fatalf("load = %#v", load)
	}
}

func TestInspectHostLoadPackageRequired(t *testing.T) {
	original := hostLoadLookPath
	hostLoadLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { hostLoadLookPath = original })

	load, err := inspectHostLoad(context.Background(), "ffmpeg", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if load.Status != HostLoadPackageRequired || load.Message != "install package ffmpeg" {
		t.Fatalf("load = %#v", load)
	}
}

func TestInspectHostLoadUnknown(t *testing.T) {
	_, err := inspectHostLoad(context.Background(), "missing", time.Now().UTC())
	if err == nil || !strings.Contains(err.Error(), "host load missing was not found") {
		t.Fatalf("error = %v", err)
	}
}

type hostLoadPackageAdapter struct {
	installed bool
	verified  bool
	verifies  int
}

func (a *hostLoadPackageAdapter) Verify(context.Context, string, string, string) (bool, error) {
	a.verifies++
	a.verified = true
	return a.installed, nil
}

func (*hostLoadPackageAdapter) Install(context.Context, string, PocketPackage) error { return nil }

func TestSupervisorRoutesHostLoadVerificationThroughInstallerManager(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	adapter := &hostLoadPackageAdapter{installed: true}
	supervisor.SetPackageAdapter(adapter)
	supervisor.SetInstallerPackageFallback(false)

	load, err := supervisor.ObserveHostLoad(context.Background(), "ffmpeg", time.Unix(10, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if !adapter.verified || load.Status != HostLoadReady || load.Path != "" {
		t.Fatalf("expected typed Installer Manager verification, adapter=%v load=%+v", adapter.verified, load)
	}
}

func TestExplicitCompositionWithoutInstallerManagerDoesNotProbeHostLoadDirectly(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetInstallerPackageFallback(false)

	load, err := supervisor.ObserveHostLoad(context.Background(), "ffmpeg", time.Unix(10, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if load.Status != HostLoadPackageRequired || load.Path != "" {
		t.Fatalf("expected missing Installer Manager capability, got %+v", load)
	}
}

func TestHostLoadTasksUseInstallerManagerForDetectionAndVerification(t *testing.T) {
	adapter := &hostLoadPackageAdapter{}
	taskAdapter := hostLoadTaskAdapter{Package: adapter}

	detect, err := taskAdapter.Execute(context.Background(), LoadTask{Action: LoadTaskDetectBinary, Binary: "ffmpeg"})
	if err != nil || detect.Status != LoadTaskReady || adapter.verifies != 1 {
		t.Fatalf("binary detection did not use Installer Manager: result=%+v verifies=%d err=%v", detect, adapter.verifies, err)
	}
	verify, err := taskAdapter.Execute(context.Background(), LoadTask{Action: LoadTaskVerify, Capability: "display.recording"})
	if err != nil || verify.Status != LoadTaskBlocked || adapter.verifies != 2 {
		t.Fatalf("capability verification did not use Installer Manager: result=%+v verifies=%d err=%v", verify, adapter.verifies, err)
	}
}
