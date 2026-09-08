package extensionhost

import (
	"context"
	"errors"
	"testing"

	extension "github.com/akive/xallet/backend/protocol/extension"
)

type testAdmission struct {
	err   error
	calls int
}

func (a *testAdmission) AdmitExtension(context.Context, extension.Descriptor, extension.Selection) error {
	a.calls++
	return a.err
}

type testRuntime struct {
	drain, stop int
	healthErr   error
}

func (r *testRuntime) Health(context.Context) error { return r.healthErr }
func (r *testRuntime) Drain(context.Context) error  { r.drain++; return nil }
func (r *testRuntime) Stop(context.Context) error   { r.stop++; return nil }

type testFactory struct {
	descriptor extension.Descriptor
	runtime    *testRuntime
	calls      int
	err        error
}

func (f *testFactory) Descriptor() extension.Descriptor { return f.descriptor }
func (f *testFactory) Activate(context.Context, Instance) (Runtime, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.runtime, nil
}
func testDescriptor() extension.Descriptor {
	return extension.Descriptor{Protocol: extension.Version, ID: "http", Version: "1", Modes: []extension.Mode{extension.ModeCompiledIn}, Contributions: []extension.Contribution{{ID: "routes", Point: extension.PointAPIInterface, ContractVersion: extension.Version}}}
}
func testRegistration(factory *testFactory) Registration {
	return Registration{Factory: factory, Selection: extension.Selection{ImplementationID: "http", ContributionID: "routes", Mode: extension.ModeCompiledIn}}
}

func TestAdmissionPrecedesActivationAndFencesReplacement(t *testing.T) {
	admission := &testAdmission{}
	registry := New(admission)
	firstRuntime := &testRuntime{}
	first := &testFactory{descriptor: testDescriptor(), runtime: firstRuntime}
	if err := registry.Apply(context.Background(), []Registration{testRegistration(first)}); err != nil {
		t.Fatal(err)
	}
	active := registry.Active()
	if len(active) != 1 || active[0].Generation == 0 || first.calls != 1 || admission.calls != 1 {
		t.Fatal("first activation was not admitted and published")
	}
	invocation := extension.Invocation{Protocol: extension.Version, InstanceID: active[0].ID, Generation: active[0].Generation, ContributionID: "routes", RequestID: "request", Operation: "http.handle"}
	if !registry.Accepts(invocation) {
		t.Fatal("active invocation rejected")
	}
	second := &testFactory{descriptor: testDescriptor(), runtime: &testRuntime{}}
	if err := registry.Apply(context.Background(), []Registration{testRegistration(second)}); err != nil {
		t.Fatal(err)
	}
	if registry.Accepts(invocation) || firstRuntime.drain != 1 || firstRuntime.stop != 1 {
		t.Fatal("replacement did not fence and drain old instance")
	}
}

func TestFailedAdmissionDoesNotInitialize(t *testing.T) {
	admission := &testAdmission{err: errors.New("denied")}
	factory := &testFactory{descriptor: testDescriptor(), runtime: &testRuntime{}}
	if err := New(admission).Apply(context.Background(), []Registration{testRegistration(factory)}); err == nil || factory.calls != 0 {
		t.Fatal("unadmitted extension initialized")
	}
}

func TestFailedActivationCleansUpEarlierInstances(t *testing.T) {
	registry := New(&testAdmission{})
	firstRuntime := &testRuntime{}
	first := &testFactory{descriptor: testDescriptor(), runtime: firstRuntime}
	secondDescriptor := testDescriptor()
	secondDescriptor.ID = "second"
	second := &testFactory{descriptor: secondDescriptor, runtime: &testRuntime{}, err: errors.New("broken")}
	secondSelection := testRegistration(second)
	secondSelection.Selection.ImplementationID = "second"
	if err := registry.Apply(context.Background(), []Registration{testRegistration(first), secondSelection}); err == nil {
		t.Fatal("partial activation accepted")
	}
	if firstRuntime.drain != 1 || firstRuntime.stop != 1 || len(registry.Active()) != 0 {
		t.Fatal("partially activated extension leaked")
	}
}
