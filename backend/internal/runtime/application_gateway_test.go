package runtime

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestApplicationGatewayAllocatesRoutesAndFailsOverReplicas(t *testing.T) {
	gateway := NewApplicationGateway()
	plan := ApplicationPlan{
		ApplicationID: "gateway-demo",
		Services:      []PlannedService{{ServiceID: "api", Replicas: 2, EngineID: EngineDocker}},
		Routes: []PlannedRoute{{
			FromService: "worker", ToService: "api", Endpoint: "http",
			Protocol: "http", Hostname: "api.gateway-demo.xt",
		}},
	}
	prepared, err := gateway.Prepare(plan)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gateway.Stop(plan.ApplicationID) })
	if len(prepared.Routes) != 1 || prepared.Routes[0].GatewayPort == 0 || len(prepared.Routes[0].BackendPorts) != 2 {
		t.Fatalf("unexpected prepared route %+v", prepared.Routes)
	}
	if prepared.Routes[0].URL != fmt.Sprintf("http://api.gateway-demo.xt:%d", prepared.Routes[0].GatewayPort) {
		t.Fatalf("unexpected gateway URL %q", prepared.Routes[0].URL)
	}
	fingerprint, err := planFingerprint(prepared)
	if err != nil {
		t.Fatal(err)
	}
	baseFingerprint, err := planFingerprint(plan)
	if err != nil {
		t.Fatal(err)
	}
	if fingerprint != baseFingerprint {
		t.Fatalf("runtime port allocation changed plan identity: %s != %s", fingerprint, baseFingerprint)
	}
	resolved := gateway.Endpoints("gateway-demo", "api", 2, map[string]EndpointSpec{
		"http": {Target: 8080, Protocol: "http", Visibility: "application"},
	})
	if resolved["http"].Published != prepared.Routes[0].BackendPorts[1] || resolved["http"].Visibility != "private" {
		t.Fatalf("unexpected engine endpoint %+v", resolved["http"])
	}

	// Start only replica two. The gateway must skip the unavailable first
	// upstream and forward to the healthy reachable replica.
	upstream, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", prepared.Routes[0].BackendPorts[1]))
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	go func() {
		connection, acceptErr := upstream.Accept()
		if acceptErr != nil {
			return
		}
		defer connection.Close()
		_, _ = bufio.NewReader(connection).ReadString('\n')
		_, _ = connection.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 7\r\n\r\nreplica"))
	}()

	connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", prepared.Routes[0].GatewayPort), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Write([]byte("GET / HTTP/1.1\r\nHost: api.gateway-demo.xt\r\n\r\n"))
	payload, err := bufio.NewReader(connection).ReadString('a')
	_ = connection.Close()
	if err != nil || !strings.Contains(payload, "replica") {
		t.Fatalf("gateway response %q err=%v", payload, err)
	}
	stats := gateway.Stats("gateway-demo", "api", "http")
	if stats.Connections != 1 || stats.DialFailures == 0 {
		t.Fatalf("unexpected gateway stats %+v", stats)
	}
}

func TestApplicationGatewayStopsListener(t *testing.T) {
	gateway := NewApplicationGateway()
	prepared, err := gateway.Prepare(ApplicationPlan{
		ApplicationID: "stop-demo",
		Services:      []PlannedService{{ServiceID: "api", Replicas: 1}},
		Routes: []PlannedRoute{{
			FromService: "worker", ToService: "api", Endpoint: "tcp",
			Protocol: "tcp", Hostname: "api.stop-demo.xt",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	port := prepared.Routes[0].GatewayPort
	gateway.Stop("stop-demo")
	connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
	if connection != nil {
		_ = connection.Close()
	}
	if err == nil {
		t.Fatal("gateway listener remained reachable after stop")
	}
}

func TestApplicationGatewayRestoresPersistedPorts(t *testing.T) {
	gateway := NewApplicationGateway()
	plan := ApplicationPlan{
		ApplicationID: "restore-demo",
		Services:      []PlannedService{{ServiceID: "api", Replicas: 1}},
		Routes: []PlannedRoute{{
			FromService: "worker", ToService: "api", Endpoint: "tcp",
			Protocol: "tcp", Hostname: "api.restore-demo.xt",
		}},
	}
	prepared, err := gateway.Prepare(plan)
	if err != nil {
		t.Fatal(err)
	}
	gateway.Stop(plan.ApplicationID)
	restored, err := gateway.Prepare(prepared)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gateway.Stop(plan.ApplicationID) })
	if restored.Routes[0].GatewayPort != prepared.Routes[0].GatewayPort ||
		restored.Routes[0].BackendPorts[0] != prepared.Routes[0].BackendPorts[0] {
		t.Fatalf("gateway did not restore persisted allocation: before=%+v after=%+v", prepared.Routes[0], restored.Routes[0])
	}
}
