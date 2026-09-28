// Package networktarget derives the bounded Host network intent shared by
// Packages that make an outbound URL connection. It deliberately keeps HTTP
// paths, query values, credentials, and payloads out of the Host permit.
package networktarget

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	hostprotocol "github.com/xallet/xallet/protocol/host"
)

// ConnectIntent returns the exact host, port, and scheme that a Host broker
// must permit before a Package connects to rawURL. URL credentials are never
// accepted because they would otherwise cross a Package request boundary.
func ConnectIntent(rawURL string) (hostprotocol.NetworkIntent, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return hostprotocol.NetworkIntent{}, err
	}
	if parsed.User != nil {
		return hostprotocol.NetworkIntent{}, fmt.Errorf("network URL cannot contain credentials")
	}
	port, err := portFor(parsed)
	if err != nil {
		return hostprotocol.NetworkIntent{}, err
	}
	intent := hostprotocol.NetworkIntent{
		Operation: "connect",
		Protocol:  strings.ToLower(strings.TrimSpace(parsed.Scheme)),
		Host:      parsed.Hostname(),
		Port:      port,
	}
	return intent, intent.Validate()
}

// TCPConnectIntent returns the exact TCP destination that a Host broker must
// permit before a Package opens a socket. It accepts only a concrete host:port
// pair, never an URL or an implicit port.
func TCPConnectIntent(address string) (hostprotocol.NetworkIntent, error) {
	host, rawPort, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil || strings.TrimSpace(host) == "" {
		return hostprotocol.NetworkIntent{}, fmt.Errorf("TCP address must be a concrete host:port pair")
	}
	if strings.ContainsAny(host, "\x00/\\?#@ \t\r\n") {
		return hostprotocol.NetworkIntent{}, fmt.Errorf("TCP address contains an invalid host")
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		return hostprotocol.NetworkIntent{}, fmt.Errorf("TCP address port is invalid")
	}
	intent := hostprotocol.NetworkIntent{Operation: "connect", Protocol: "tcp", Host: host, Port: port}
	return intent, intent.Validate()
}

// LoopbackTCPConnectIntent narrows a TCP probe to a literal local loopback
// endpoint. VM guest health probes use this so a manifest port cannot become
// an unexpected remote network destination.
func LoopbackTCPConnectIntent(address string) (hostprotocol.NetworkIntent, error) {
	intent, err := TCPConnectIntent(address)
	if err != nil {
		return hostprotocol.NetworkIntent{}, err
	}
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(intent.Host), "[]"))
	if ip == nil || !ip.IsLoopback() {
		return hostprotocol.NetworkIntent{}, fmt.Errorf("TCP address must use a literal loopback host")
	}
	return intent, nil
}

func portFor(parsed *url.URL) (int, error) {
	if parsed == nil {
		return 0, fmt.Errorf("network URL is required")
	}
	if value := parsed.Port(); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil {
			return 0, fmt.Errorf("network URL port is invalid")
		}
		return port, nil
	}
	switch strings.ToLower(strings.TrimSpace(parsed.Scheme)) {
	case "http", "ws":
		return 80, nil
	case "https", "wss":
		return 443, nil
	default:
		return 0, fmt.Errorf("network URL must use a supported scheme")
	}
}
