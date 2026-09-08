package runtime

import (
	"path/filepath"
	"testing"
)

func TestPluginExecutablePlatformSuffix(t *testing.T) {
	for _, tc := range []struct{ platform, input, want string }{
		{"windows", "dist/packages/xallet-package-demo", "dist/packages/xallet-package-demo.exe"},
		{"windows", "dist/packages/demo.EXE", "dist/packages/demo.EXE"},
		{"windows", "dist/packages/demo.cmd", "dist/packages/demo.cmd"},
		{"windows", "dir.with.dots/demo", "dir.with.dots/demo.exe"},
		{"windows", "", ""},
		{"darwin", "dist/packages/demo", "dist/packages/demo"},
		{"linux", "dist/packages/demo", "dist/packages/demo"},
	} {
		t.Run(tc.platform+"/"+tc.input, func(t *testing.T) {
			root := t.TempDir()
			want := tc.want
			if want != "" {
				want = filepath.Join(root, want)
			}
			if got := pluginExecutableForPlatform(PluginManifest{Executable: tc.input}, root, tc.platform, "amd64"); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

func TestPluginExecutableSelectsTargetArtifact(t *testing.T) {
	manifest := PluginManifest{Artifacts: []PluginArtifact{
		{OS: "linux", Arch: "amd64", Executable: "linux-driver"},
		{OS: "windows", Arch: "arm64", Executable: "arm-driver"},
		{OS: "windows", Arch: "amd64", Executable: "win-driver"},
	}}
	root := t.TempDir()
	if got := pluginExecutableForPlatform(manifest, root, "windows", "amd64"); got != filepath.Join(root, "win-driver.exe") {
		t.Fatal("incorrect Windows artifact selection")
	}
	manifest.Executable = "explicit-driver"
	if got := pluginExecutableForPlatform(manifest, root, "windows", "amd64"); got != filepath.Join(root, "explicit-driver.exe") {
		t.Fatal("explicit executable lost precedence")
	}
}
