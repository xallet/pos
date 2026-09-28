package runtimeinstall

import (
	"os/exec"
	"strings"
	"testing"
)

func TestLaunchAgentPassesNativePlistValidation(t *testing.T) {
	c := testConfig("darwin")
	c.Root = `/tmp/a&b"`
	d, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/usr/bin/plutil", "-lint", "-")
	cmd.Stdin = strings.NewReader(d.Content)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plist validation: %v: %s", err, output)
	}
}
