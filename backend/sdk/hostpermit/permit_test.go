package hostpermit

import (
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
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
