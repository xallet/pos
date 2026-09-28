package runtime

import "testing"

func TestOCIContainerCommandIncludesDriverExecutable(t *testing.T) {
	got := ociContainerCommand("sh", []string{"-c", "sleep 60"})
	want := []string{"sh", "-c", "sleep 60"}
	if len(got) != len(want) {
		t.Fatalf("command length = %d, want %d: %#v", len(got), len(want), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("command[%d] = %q, want %q: %#v", index, got[index], want[index], got)
		}
	}
}

func TestOCIContainerCommandPreservesArgumentOnlyCommand(t *testing.T) {
	want := []string{"/bin/sh", "-c", "echo ready"}
	got := ociContainerCommand("", want)
	if len(got) != len(want) {
		t.Fatalf("command length = %d, want %d: %#v", len(got), len(want), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("command[%d] = %q, want %q: %#v", index, got[index], want[index], got)
		}
	}
	got[0] = "changed"
	if want[0] != "/bin/sh" {
		t.Fatal("argument-only command was not copied")
	}
}
