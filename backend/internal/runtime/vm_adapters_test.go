package runtime

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestParseVMAdapters(t *testing.T) {
	table := []struct {
		in      string
		want    []VMHypervisor
		wantErr bool
	}{
		{in: "qemu,vz", want: []VMHypervisor{HypervisorQEMU, HypervisorVirtualization}},
		{in: "qemu, qemu, vz", want: []VMHypervisor{HypervisorQEMU, HypervisorVirtualization}},
		{in: "utm", want: []VMHypervisor{HypervisorUTM}},
		{in: "deploy-command", want: []VMHypervisor{HypervisorDeployCommand}},
		{in: "", want: nil},
		{in: "bogus", wantErr: true},
	}
	for _, entry := range table {
		got, err := ParseVMAdapters(entry.in)
		if (err != nil) != entry.wantErr {
			t.Fatalf("ParseVMAdapters(%q) err=%v wantErr=%v", entry.in, err, entry.wantErr)
		}
		if len(got) != len(entry.want) {
			t.Fatalf("ParseVMAdapters(%q) = %v want %v", entry.in, got, entry.want)
		}
		for i := range got {
			if got[i] != entry.want[i] {
				t.Fatalf("ParseVMAdapters(%q)[%d] = %v want %v", entry.in, i, got[i], entry.want[i])
			}
		}
	}
}

func TestExternalVMHypervisor(t *testing.T) {
	if !isExternalVMHypervisor(HypervisorUTM) {
		t.Fatal("utm should be external")
	}
	if !isExternalVMHypervisor(HypervisorDeployCommand) {
		t.Fatal("deploy-command should be external")
	}
	if isExternalVMHypervisor(HypervisorQEMU) {
		t.Fatal("qemu should not be external")
	}
}

func TestUTMInstanceName(t *testing.T) {
	driver := &Driver{Image: "xallet-vm/ubuntu:24.04"}
	name := utmInstanceName(driver)
	if !strings.Contains(name, "xallet-vm-ubuntu") {
		t.Fatalf("unexpected utm instance name %q", name)
	}
	if name != utmInstanceName(driver) {
		t.Fatal("utm instance name should be stable")
	}
}

func TestExternalVMCommand(t *testing.T) {
	if externalVMCommand(&Driver{Hypervisor: HypervisorUTM, Image: "xallet-vm/ubuntu"}) != "utmctl boot xallet-vm-ubuntu" {
		t.Fatal("expected synthesized utmctl boot command")
	}
	if externalVMCommand(&Driver{Hypervisor: HypervisorUTM, Image: "x", Command: "utmctl boot custom"}) != "utmctl boot custom" {
		t.Fatal("explicit command should win for utm")
	}
	if externalVMCommand(&Driver{Hypervisor: HypervisorDeployCommand}) != "" {
		t.Fatal("deploy-command without command should be empty")
	}
}

type recordingRunner struct {
	mu    sync.Mutex
	calls []string
}

func (r *recordingRunner) Run(ctx context.Context, dir string, env map[string]string, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, strings.Join(append([]string{name}, args...), " "))
	return []byte("ok"), nil
}

func (r *recordingRunner) callsCopy() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func TestRunExternalVMCommandUTM(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	driver := &Driver{Kind: DriverVirtualMachine, Hypervisor: HypervisorUTM, Image: "xallet-vm/ubuntu"}
	workload := Manifest{ID: "vm-1", ServiceID: "vm-1"}
	state, err := su.runExternalVMCommand(context.Background(), workload, driver)
	if err != nil {
		t.Fatalf("run utm command: %v", err)
	}
	if state.Status != StatusStopped {
		t.Fatalf("expected stopped, got %s", state.Status)
	}
	calls := runner.callsCopy()
	if len(calls) != 1 || calls[0] != "utmctl boot xallet-vm-ubuntu" {
		t.Fatalf("unexpected runner calls: %v", calls)
	}
}

func TestRunExternalVMStopUTM(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	driver := &Driver{Kind: DriverVirtualMachine, Hypervisor: HypervisorUTM, Image: "xallet-vm/ubuntu"}
	workload := Manifest{ID: "vm-1", ServiceID: "vm-1"}
	if _, err := su.runExternalVMStop(context.Background(), workload, driver); err != nil {
		t.Fatalf("run utm stop: %v", err)
	}
	calls := runner.callsCopy()
	if len(calls) != 1 || calls[0] != "utmctl stop xallet-vm-ubuntu" {
		t.Fatalf("unexpected runner calls: %v", calls)
	}

	// deploy-command has no stop verb and must not invoke anything.
	deploy := &Driver{Kind: DriverVirtualMachine, Hypervisor: HypervisorDeployCommand, Command: "limactl x"}
	if _, err := su.runExternalVMStop(context.Background(), workload, deploy); err != nil {
		t.Fatalf("deploy stop: %v", err)
	}
	if len(runner.callsCopy()) != 1 {
		t.Fatalf("deploy-command should not run a stop command: %v", runner.callsCopy())
	}
}

func TestConfigureVMAdapters(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	su.ConfigureVMAdapters(HypervisorQEMU, HypervisorVirtualization)
	seen := map[VMHypervisor]bool{}
	for _, a := range su.AvailableVMAdapters() {
		seen[a] = true
	}
	if !seen[HypervisorQEMU] {
		t.Fatalf("qemu should be configured: %v", su.AvailableVMAdapters())
	}
	if _, ok := su.vmManagerFor(HypervisorQEMU); !ok {
		t.Fatal("qemu manager not available")
	}
}
