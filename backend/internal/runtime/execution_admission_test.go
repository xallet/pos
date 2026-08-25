package runtime

import (
	"context"
	"testing"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type admissionTestPackage struct {
	id string
}

func (p admissionTestPackage) ID() string { return p.id }

func (p admissionTestPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{ID: p.id, Version: "0.1.0", Protocol: pluginprotocol.Version}
}

func (p admissionTestPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p admissionTestPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func TestAdmitPackageInvocationBindsPackageNodeAndAuthorization(t *testing.T) {
	invocation, err := admitPackageInvocation(PluginInvocation{
		Operation: pluginprotocol.OperationApply,
		PackageID: "xallet.io/installer-manager",
		NodeID:    "node-local",
		Load:      Manifest{ID: "installer:python"},
	}, admissionTestPackage{id: "xallet.io/installer-manager"}, packageprotocol.RoleManager)
	if err != nil {
		t.Fatal(err)
	}
	if invocation.PackageID != "xallet.io/installer-manager" || invocation.NodeID != "node-local" {
		t.Fatalf("admission did not preserve selected Package/Node: %+v", invocation)
	}
	if invocation.Authorization == nil || !invocation.Authorization.AllowsAction() {
		t.Fatalf("admission did not attach an allowing authorization context: %+v", invocation.Authorization)
	}
	if invocation.Authorization.Capability != "manager.apply" || invocation.Authorization.Action != pluginprotocol.OperationApply {
		t.Fatalf("authorization was not bound to the Manager operation: %+v", invocation.Authorization)
	}
}

func TestAdmitPackageInvocationRejectsPendingAuthorization(t *testing.T) {
	_, err := admitPackageInvocation(PluginInvocation{
		Operation: pluginprotocol.OperationRemove,
		PackageID: "xallet.io/display-organizer",
		Load:      Manifest{ID: "display:remove"},
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion,
			Decision: packageprotocol.AuthorizationPending,
			Reason:   "approval required",
		},
	}, admissionTestPackage{id: "xallet.io/display-organizer"}, packageprotocol.RoleOrganizer)
	if err == nil {
		t.Fatal("pending Package execution must be rejected before invocation")
	}
}
