//go:build !windows

package runtime

import (
	"context"
	"net"
	"os"
	"testing"
)

func TestInterfaceFacadeEndpointRecovery(t *testing.T) {
	for _, state := range []string{"stale", "live", "regular"} {
		t.Run(state, func(t *testing.T) {
			root, err := os.MkdirTemp("/tmp", "xf-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(root)
			endpoint, err := packageIPCEndpoint(root, "interface-facade")
			if err != nil {
				t.Fatal(err)
			}
			if state == "regular" {
				if err := os.WriteFile(endpoint, []byte("preserve"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: endpoint, Net: "unix"})
				if err != nil {
					t.Fatal(err)
				}
				listener.SetUnlinkOnClose(false)
				defer listener.Close()
				if state == "stale" {
					if err := listener.Close(); err != nil {
						t.Fatal(err)
					}
				}
			}
			catalog := NewCatalog(nil)
			store := NewStore(HostDesktop, catalog)
			server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, nil))
			err = server.StartInterfaceFacade(context.Background())
			defer server.StopInterfaceFacade(context.Background())
			if state == "stale" {
				if err != nil {
					t.Fatal(err)
				}
				connection, err := net.Dial("unix", endpoint)
				if err != nil {
					t.Fatal("recovered endpoint not reachable")
				}
				connection.Close()
			} else {
				if err == nil {
					t.Fatal("occupied endpoint accepted")
				}
				if state == "regular" {
					contents, err := os.ReadFile(endpoint)
					if err != nil || string(contents) != "preserve" {
						t.Fatal("file changed")
					}
				} else {
					connection, err := net.Dial("unix", endpoint)
					if err != nil {
						t.Fatal("existing listener displaced")
					}
					connection.Close()
				}
			}
		})
	}
}
