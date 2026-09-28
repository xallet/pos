package hostpermit

import (
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
)

func TestValidateRejectsChangedFilesystemIntent(t *testing.T) {
	now := time.Now().UTC()
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin:apply", Operation: pluginprotocol.OperationApply,
		PackageID: "xallet.io/filesystem-organizer", NodeID: "node:main", LoadID: "volume:one",
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: "volume:one", Decision: packageprotocol.AuthorizationApproved,
			Action: "apply", Capability: "organizer.apply", PackageID: "xallet.io/filesystem-organizer", NodeID: "node:main",
			CapabilityContext: []string{string(hostprotocol.CapabilityFilesystemWrite)},
		},
	}
	bind := func(path string) func(*hostprotocol.EnforcementRequest) {
		return func(value *hostprotocol.EnforcementRequest) {
			value.Filesystem = &hostprotocol.FilesystemIntent{Operation: "create", Path: path}
		}
	}
	wanted, err := Request(request, hostprotocol.CapabilityFilesystemWrite, bind("/private/volume"))
	if err != nil {
		t.Fatal(err)
	}
	permit, err := hostprotocol.NewCapabilityPermit(wanted, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	permit.NativeTarget = "/private/volume"
	request.HostDecisions = []hostprotocol.EnforcementDecision{{
		Protocol: hostprotocol.Version, RequestID: wanted.RequestID, Capability: wanted.Capability,
		Allowed: true, Code: "host.filesystem.allowed", Reason: "allowed", EnforcedAt: now, Permit: &permit,
	}}
	if err := Validate(request, hostprotocol.CapabilityFilesystemWrite, bind("/private/other"), now); err == nil {
		t.Fatal("changed filesystem intent must not consume the permit")
	}
	if err := Validate(request, hostprotocol.CapabilityFilesystemWrite, bind("/private/volume"), now); err != nil {
		t.Fatalf("validate exact filesystem permit: %v", err)
	}
	target, err := FilesystemTarget(request, hostprotocol.CapabilityFilesystemWrite, bind("/private/volume"), now)
	if err != nil {
		t.Fatalf("resolve exact filesystem permit: %v", err)
	}
	if target != "/private/volume" {
		t.Fatalf("unexpected permitted target %q", target)
	}
}

func TestValidateFindsTheMatchingPermitWhenSeveralShareACapability(t *testing.T) {
	now := time.Now().UTC()
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "gateway:apply", Operation: pluginprotocol.OperationApply,
		PackageID: "xallet.io/application-gateway", NodeID: "node:main", PocketID: "pocket:one", ItemID: "gateway", LoadID: "gateway:pocket:one",
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: "gateway:pocket:one", Decision: packageprotocol.AuthorizationApproved,
			Action: "apply", Capability: "organizer.apply", PackageID: "xallet.io/application-gateway", NodeID: "node:main",
			PocketID: "pocket:one", ItemID: "gateway", CapabilityContext: []string{string(hostprotocol.CapabilityNetworkConnect)},
		},
	}
	bind := func(port int) func(*hostprotocol.EnforcementRequest) {
		return func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "connect", Protocol: "tcp", Host: "127.0.0.1", Port: port}
		}
	}
	first, err := Request(request, hostprotocol.CapabilityNetworkConnect, bind(31001))
	if err != nil {
		t.Fatal(err)
	}
	firstPermit, err := hostprotocol.NewCapabilityPermit(first, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Request(request, hostprotocol.CapabilityNetworkConnect, bind(31002))
	if err != nil {
		t.Fatal(err)
	}
	secondPermit, err := hostprotocol.NewCapabilityPermit(second, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	request.HostDecisions = []hostprotocol.EnforcementDecision{
		{Protocol: hostprotocol.Version, RequestID: first.RequestID, Capability: first.Capability, Allowed: true, Code: "host.network.allowed", Reason: "allowed", EnforcedAt: now, Permit: &firstPermit},
		{Protocol: hostprotocol.Version, RequestID: second.RequestID, Capability: second.Capability, Allowed: true, Code: "host.network.allowed", Reason: "allowed", EnforcedAt: now, Permit: &secondPermit},
	}
	if err := Validate(request, hostprotocol.CapabilityNetworkConnect, bind(31002), now); err != nil {
		t.Fatalf("matching permit behind another same-capability permit was not found: %v", err)
	}
}
