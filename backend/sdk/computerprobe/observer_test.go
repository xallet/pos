package computerprobe

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
)

func TestObserveReturnsPlacementSafeComputerFacts(t *testing.T) {
	files := map[string][]byte{
		"/sys/fs/cgroup/cpu.max":    []byte("200000 100000\n"),
		"/proc/meminfo":             []byte("MemTotal:       8192 kB\n"),
		"/sys/fs/cgroup/memory.max": []byte("4096000\n"),
		"/proc/1/cgroup":            []byte("0::/kubepods/burstable\n"),
	}
	value, err := New(Config{
		OS: "linux", Arch: "amd64", Runtime: "go1.test", CPUCount: func() int { return 4 },
		ReadFile: func(path string) ([]byte, error) {
			data, ok := files[path]
			if !ok {
				return nil, errors.New("missing")
			}
			return data, nil
		},
		Stat: func(string) error { return errors.New("missing") }, LookupEnv: func(string) (string, bool) { return "", false },
		Interfaces: func() ([]net.Interface, error) { return []net.Interface{{Flags: net.FlagUp}}, nil },
		Addrs:      func(net.Interface) ([]net.Addr, error) { return []net.Addr{testAddr{}}, nil },
		ObservedAt: func() time.Time { return time.Unix(10, 0).UTC() },
	}).Observe(context.Background(), computerprotocol.NewRequest("computer-1"))
	if err != nil || value.CPUCapacity != 2 || value.MemoryCapacityBytes != 4096000 || !value.Containerized || !value.Network.PrivateNetwork {
		t.Fatalf("value=%+v err=%v", value, err)
	}
}

type testAddr struct{}

func (testAddr) Network() string { return "ip" }
func (testAddr) String() string  { return "10.0.0.2/24" }
