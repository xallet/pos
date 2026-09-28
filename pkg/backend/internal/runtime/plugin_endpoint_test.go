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
						if len([]byte(endpoint)) > portableUnixSocketPathLimit || len(filepath.Base(endpoint)) != 37 {
							t.Fatalf("unbounded endpoint: %s", endpoint)
						}
					}
				}
			}
		})
	}
}

func TestPackageIPCEndpointShortensLongUnixRootsWithoutCollisions(t *testing.T) {
	rootA := filepath.Join("/tmp", strings.Repeat("long-a-", 30))
	rootB := filepath.Join("/tmp", strings.Repeat("long-b-", 30))
	endpointA, err := packageIPCEndpointName(rootA, "xallet.io/test", "darwin")
	if err != nil {
		t.Fatal(err)
	}
	endpointB, err := packageIPCEndpointName(rootB, "xallet.io/test", "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if endpointA == endpointB {
		t.Fatal("long instance roots share a shortened IPC endpoint")
	}
	if len([]byte(endpointA)) > portableUnixSocketPathLimit || !strings.HasPrefix(endpointA, "/tmp/xallet-ipc-") {
		t.Fatalf("long endpoint was not shortened safely: %s", endpointA)
	}
	again, err := packageIPCEndpointName(rootA, " XALLET.IO/TEST ", "linux")
	if err != nil || again != endpointA {
		t.Fatalf("shortened endpoint is unstable: %s %s %v", endpointA, again, err)
	}
}
