package computerobserver

import (
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerReturnsTypedComputerObservation(t *testing.T) {
	files := map[string][]byte{
		"/sys/fs/cgroup/cpu.max":    []byte("200000 100000\n"),
		"/proc/meminfo":             []byte("MemTotal:       8192 kB\n"),
		"/sys/fs/cgroup/memory.max": []byte("4096000\n"),
		"/proc/1/cgroup":            []byte("0::/kubepods/burstable\n"),
	}
	handler := NewHandler(Config{
		OS: "linux", Arch: "amd64", Runtime: "go1.test", CPUCount: func() int { return 4 },
		ReadFile: func(path string) ([]byte, error) {
			value, ok := files[path]
			if !ok {
				return nil, errors.New("missing")
			}
			return value, nil
		},
		Stat: func(string) error { return errors.New("missing") }, LookupEnv: func(string) (string, bool) { return "", false },
		Interfaces: func() ([]net.Interface, error) {
			return []net.Interface{{Flags: net.FlagUp}, {Flags: net.FlagLoopback | net.FlagUp}}, nil
		},
		Addrs: func(iface net.Interface) ([]net.Addr, error) {
			if iface.Flags&net.FlagLoopback == 0 {
				return []net.Addr{testAddr{}}, nil
			}
			return nil, nil
		},
		ObservedAt: func() time.Time { return time.Unix(10, 0).UTC() },
	})
	result := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "computer-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	if !result.OK || result.Result == nil || result.Result.Output != "" {
		t.Fatalf("unexpected response: %+v", result)
	}
	var value computerprotocol.Response
	if err := json.Unmarshal(result.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Protocol != computerprotocol.Version || value.RequestID != "computer-1" || !value.OK || value.CPUCapacity != 2 || value.MemoryCapacityBytes != 4096000 || !value.Containerized || !value.Network.Online || !value.Network.PrivateNetwork {
		t.Fatalf("unexpected typed observation: %+v", value)
	}
}

type testAddr struct{}

func (testAddr) Network() string { return "ip" }
func (testAddr) String() string  { return "10.0.0.2/24" }
