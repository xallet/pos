package runtime

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	driveprotocol "github.com/akive/xallet/backend/protocol/drive"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingDriveMountPackage struct {
	invocations []PluginInvocation
}

func (p *recordingDriveMountPackage) ID() string { return driveMountPackageID }

func (p *recordingDriveMountPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{"apply", "remove", "health"}, Provides: []string{"storage.mount"},
	}
}

func (p *recordingDriveMountPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingDriveMountPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingDriveMountPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var request driveprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	response := driveprotocol.Response{
		Protocol: driveprotocol.Version, RequestID: request.RequestID, OK: true,
		Status: "mounted", Adapter: "recording-drive-package", Remote: "box:/Apps", MountPoint: request.MountPoint,
		PID: 4401, Identity: "recording-drive-process",
	}
	if request.Operation == driveprotocol.OperationUnmount {
		response.Status = "unmounted"
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Status: response.Status, Payload: payload}, nil
}

func TestDriveMountUsesSelectedOrganizerPackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	packageMount := &recordingDriveMountPackage{}
	supervisor.plugins.Register(packageMount)
	supervisor.configureDriveMountOrganizerPackagesLocked([]PluginManifest{{
		ID: packageMount.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{"apply", "remove", "health"}, Provides: []string{"storage.mount"},
	}})
	supervisor.SetDriveMountPackageFallback(false)

	drive, err := supervisor.CreateDrive(context.Background(), "box", "Box", "/Apps", "secrets:box", nil)
	if err != nil {
		t.Fatal(err)
	}
	disk, err := supervisor.CreateDiskFromDrive(context.Background(), "box-cache", drive.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(disk.HostPath, 0o700); err != nil {
		t.Fatal(err)
	}
	mounted, err := supervisor.MountDriveDisk(context.Background(), disk.ID, "grant-package")
	if err != nil {
		t.Fatalf("mount through Organizer Package: %v", err)
	}
	if mounted.Status != DriveMountMounted || mounted.Adapter != "recording-drive-package" || mounted.PID != 4401 {
		t.Fatalf("unexpected Package mount record: %+v", mounted)
	}
	if len(packageMount.invocations) != 1 || packageMount.invocations[0].Operation != pluginprotocol.OperationApply {
		t.Fatalf("mount did not cross the selected Organizer Package: %+v", packageMount.invocations)
	}
	if string(packageMount.invocations[0].Intent) == "" || strings.Contains(string(packageMount.invocations[0].Intent), "secret-value") {
		t.Fatalf("unexpected drive intent: %s", packageMount.invocations[0].Intent)
	}

	unmounted, err := supervisor.UnmountDriveDisk(context.Background(), disk.ID)
	if err != nil {
		t.Fatalf("unmount through Organizer Package: %v", err)
	}
	if unmounted.Status != DriveMountUnmounted || len(packageMount.invocations) != 2 || packageMount.invocations[1].Operation != pluginprotocol.OperationRemove {
		t.Fatalf("unmount did not cross the selected Organizer Package: record=%+v invocations=%+v", unmounted, packageMount.invocations)
	}
}

func TestExecutableDriveMounterPackageUsesPersistentIPC(t *testing.T) {
	binary := executablePackageForTest(t, "xallet-package-drive-mounter")
	root := packageIPCWorkspaceForTest(t)
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	manifest := PluginManifest{
		ID: driveMountPackageID, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{"apply", "remove", "health"}, Provides: []string{"storage.mount"},
		Executable: binary, Transport: "ipc",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{manifest}); err != nil {
		t.Fatalf("start executable Drive Mounter Package: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop executable Drive Mounter Package: %v", err)
		}
	})
	endpoint, err := packageIPCEndpoint(root, manifest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(endpoint); err != nil {
		t.Fatalf("Drive Mounter Package IPC endpoint was not created: %v; lifecycle=%+v", err, supervisor.PluginLifecycleStates())
	}
	lifecycle, err := supervisor.CheckPluginHealth(ctx, manifest.ID)
	if err != nil || lifecycle.Status != PluginStatusReady || !lifecycle.Ready || lifecycle.Health != "healthy" {
		t.Fatalf("Drive Mounter Package did not answer health over persistent IPC: state=%+v err=%v", lifecycle, err)
	}

	shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := supervisor.Shutdown(shutdownContext); err != nil {
		t.Fatalf("shutdown executable Drive Mounter Package: %v", err)
	}
	if _, err := os.Stat(endpoint); !os.IsNotExist(err) {
		t.Fatalf("Drive Mounter Package IPC endpoint survived shutdown: err=%v", err)
	}
}
