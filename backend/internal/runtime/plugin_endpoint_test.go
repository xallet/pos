package runtime

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageIPCEndpointIdentityIsolation(t *testing.T) {
	for _, platform := range []string{"darwin", "linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			seen := map[string]bool{}
			for _, root := range []string{filepath.Join(t.TempDir(), "first"), filepath.Join(t.TempDir(), "second")} {
				for _, id := range []string{"xallet.io/test", "xallet-io-test", "xallet_io_test", strings.Repeat("long", 100)} {
					endpoint, err := packageIPCEndpointName(root, id, platform)
					if err != nil {
						t.Fatal(err)
					}
					if seen[endpoint] {
						t.Fatalf("IPC collision: %s", endpoint)
					}
					seen[endpoint] = true
					again, err := packageIPCEndpointName(root, " "+strings.ToUpper(id)+" ", platform)
					if err != nil || again != endpoint {
						t.Fatalf("unstable canonical identity: %s %s %v", endpoint, again, err)
					}
					if platform != "windows" {
						rel, err := filepath.Rel(filepath.Join(root, ".xallet", "ipc"), endpoint)
						if err != nil || !filepath.IsLocal(rel) || len(rel) != 37 {
							t.Fatalf("unbounded endpoint: %s", endpoint)
						}
					}
				}
			}
		})
	}
}
