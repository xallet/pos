package hostbroker

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

func TestProcessIntentBindsCanonicalExecutableAndWorkingDirectory(t *testing.T) {
	workDir := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "work-link")
	if err := os.Symlink(workDir, linkDir); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	executable := filepath.Join(workDir, "worker.exe")
	if err := os.WriteFile(executable, []byte("worker"), 0o755); err != nil {
		t.Fatal(err)
	}
	inspection := (platformProcessInspector{}).InspectProcess(context.Background(), hostprotocol.ProcessIntent{
		Command: "./worker.exe", WorkDir: linkDir,
	})
	canonicalWorkDir, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		t.Fatal(err)
	}
	canonicalExecutable, err := filepath.EvalSymlinks(executable)
	if err != nil {
		t.Fatal(err)
	}
	if !inspection.Allowed || inspection.NativeTarget != canonicalExecutable || inspection.NativeWorkDir != canonicalWorkDir {
		t.Fatalf("process was not bound to canonical execution paths: %+v", inspection)
	}
}

func TestFilesystemIntentRejectsSymlinkTargetsAndParents(t *testing.T) {
	realDirectory := t.TempDir()
	linkRoot := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(realDirectory, linkRoot); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	canonicalRealDirectory, err := filepath.EvalSymlinks(realDirectory)
	if err != nil {
		t.Fatal(err)
	}
	read := inspectFilesystemIntent(hostprotocol.FilesystemIntent{Operation: "read", Path: linkRoot})
	if !read.Allowed || read.NativeTarget != canonicalRealDirectory {
		t.Fatalf("symlink read was not bound to its canonical target: %+v", read)
	}
	write := inspectFilesystemIntent(hostprotocol.FilesystemIntent{Operation: "write", Path: filepath.Join(linkRoot, "new-file")})
	if !write.Allowed || write.NativeTarget != filepath.Join(canonicalRealDirectory, "new-file") {
		t.Fatalf("symlink-parent write was not bound to its canonical target: %+v", write)
	}
	remove := inspectFilesystemIntent(hostprotocol.FilesystemIntent{Operation: "remove", Path: linkRoot})
	if remove.Allowed || remove.Code != "host.filesystem.symlink_denied" {
		t.Fatalf("symlink removal was not denied: %+v", remove)
	}
}

func TestFilesystemIntentAllowsDirectMissingLeaf(t *testing.T) {
	intent := hostprotocol.FilesystemIntent{Operation: "create", Path: filepath.Join(t.TempDir(), "nested", "file")}
	inspection := inspectFilesystemIntent(intent)
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(intent.Path)))
	if err != nil {
		t.Fatal(err)
	}
	if !inspection.Allowed || inspection.NativeTarget != filepath.Join(resolvedParent, "nested", "file") {
		t.Fatalf("direct create path was denied: %+v", inspection)
	}
}

func TestNetworkListenIntentRequiresConcreteLocalAddress(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "::", "*", "example.test"} {
		inspection := inspectNetworkIntent(hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: host, Port: 8080})
		if inspection.Allowed || inspection.Code != "host.network.listener_scope_denied" {
			t.Fatalf("broad listener %q was not denied: %+v", host, inspection)
		}
	}
	for _, host := range []string{"127.0.0.1", "::1", "localhost"} {
		inspection := inspectNetworkIntent(hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: host, Port: 8080})
		if !inspection.Allowed {
			t.Fatalf("local listener %q was denied: %+v", host, inspection)
		}
	}
}
