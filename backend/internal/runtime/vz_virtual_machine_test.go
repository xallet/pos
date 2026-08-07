//go:build darwin && cgo

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseVZMemoryBytes(t *testing.T) {
	table := []struct {
		in   string
		want uint64
		err  bool
	}{
		{in: "4G", want: 4 << 30},
		{in: "4GiB", want: 4 << 30},
		{in: "512M", want: 512 << 20},
		{in: "2048", want: 2048},
		{in: "", want: 1 << 30},
		{in: "bogus", err: true},
	}
	for _, entry := range table {
		got, err := parseVZMemoryBytes(entry.in)
		if (err != nil) != entry.err {
			t.Fatalf("parseVZMemoryBytes(%q) err=%v wantErr=%v", entry.in, err, entry.err)
		}
		if !entry.err && got != entry.want {
			t.Fatalf("parseVZMemoryBytes(%q) = %d want %d", entry.in, got, entry.want)
		}
	}
}

func TestVZConfigurationRequiresKernel(t *testing.T) {
	spec := VMSpec{Image: filepath.Join(t.TempDir(), "disk.raw")}
	if _, err := vzConfigurationFor(spec, nil, nil); err == nil {
		t.Fatal("expected error without VZ_KERNEL")
	}
}

func TestVZConfigurationBuilds(t *testing.T) {
	dir := t.TempDir()
	kernel := filepath.Join(dir, "vmlinuz")
	disk := filepath.Join(dir, "disk.raw")
	if err := os.WriteFile(kernel, []byte("x"), 0o600); err != nil {
		t.Fatalf("write kernel: %v", err)
	}
	zeros := make([]byte, 1<<20)
	if err := os.WriteFile(disk, zeros, 0o600); err != nil {
		t.Fatalf("write disk: %v", err)
	}
	spec := VMSpec{
		Image:  disk,
		Cpus:   "4",
		Memory: "2G",
		Environment: map[string]string{
			"VZ_KERNEL":  kernel,
			"VZ_INITRD":  kernel,
			"VZ_CMDLINE": "console=hvc0 root=/dev/vda",
		},
	}
	config, err := vzConfigurationFor(spec, nil, nil)
	if err != nil {
		t.Fatalf("build vz config: %v", err)
	}
	if config == nil {
		t.Fatal("expected non-nil vz config")
	}
}

func TestVZDiskAttachmentRequiresSource(t *testing.T) {
	spec := VMSpec{}
	if _, _, err := vzDiskAttachment(spec); err == nil {
		t.Fatal("expected error with no image or disk")
	}
}
