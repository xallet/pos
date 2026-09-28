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

func TestExplicitCompositionDisablesInProcessVirtualizerFallback(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	su.SetVirtualMachineManagers(map[VMHypervisor]VirtualMachineManager{
		HypervisorQEMU: newFakeVirtualMachineManager(HypervisorQEMU),
	})
	su.SetVirtualizerPackageFallback(false)
	if _, ok := su.vmManagerFor(HypervisorQEMU); ok {
		t.Fatal("in-process QEMU manager remained available after the Organizer fallback was disabled")
	}
	if adapters := su.AvailableVMAdapters(); len(adapters) != 0 {
		t.Fatalf("in-process virtualizer adapters remained visible: %v", adapters)
	}

	su.SetVirtualizerPackageFallback(true)
	if _, ok := su.vmManagerFor(HypervisorQEMU); !ok {
		t.Fatal("development virtualizer fallback was not restored")
	}
}
