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
	drainErr    error
	stopErr     error
	invokes     int
}

func (r *testRuntime) Health(context.Context) error { return r.healthErr }
func (r *testRuntime) Drain(context.Context) error  { r.drain++; return r.drainErr }
func (r *testRuntime) Stop(context.Context) error   { r.stop++; return r.stopErr }
func (r *testRuntime) Invoke(context.Context, extension.Invocation) ([]byte, error) {
	r.invokes++
	return []byte("invoked"), nil
}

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
	return Registration{Factory: factory, Selection: extension.Selection{ImplementationID: "http", ContributionID: "routes", ContractVersion: extension.Version, Mode: extension.ModeCompiledIn, Required: true}}
}

func TestOptionalExtensionFailureDoesNotBlockTheGeneration(t *testing.T) {
	registry := New(&testAdmission{})
	factory := &testFactory{descriptor: testDescriptor(), runtime: &testRuntime{}, err: errors.New("optional process unavailable")}
	registration := testRegistration(factory)
	registration.Selection.Required = false
	if err := registry.Apply(context.Background(), []Registration{registration}); err != nil {
		t.Fatal(err)
	}
	if active := registry.Active(); len(active) != 0 {
		t.Fatalf("failed optional extension became active: %+v", active)
	}
	failures := registry.Failures()
	if failures["http:routes"] != "extension activation failed" {
		t.Fatalf("optional extension failure was not retained safely: %+v", failures)
	}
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

func TestInvokeRequiresThePublishedGenerationAndRechecksAdmission(t *testing.T) {
	admission := &testAdmission{}
	runtime := &testRuntime{}
	registry := New(admission)
	if err := registry.Apply(context.Background(), []Registration{{Factory: &testFactory{descriptor: testDescriptor(), runtime: runtime}, Selection: extension.Selection{
		ImplementationID: "http", ContributionID: "routes", ContractVersion: extension.Version, Mode: extension.ModeCompiledIn, Required: true,
	}}}); err != nil {
		t.Fatal(err)
	}
	active := registry.Active()[0]
	invocation := extension.Invocation{Protocol: extension.Version, InstanceID: active.ID, Generation: active.Generation, ContributionID: "routes", RequestID: "request", Operation: "invoke"}
	payload, err := registry.Invoke(context.Background(), invocation)
	if err != nil || string(payload) != "invoked" || runtime.invokes != 1 || admission.calls != 2 {
		t.Fatalf("active invocation = %q, %v; invokes=%d admissions=%d", payload, err, runtime.invokes, admission.calls)
	}
	invocation.Generation++
	if _, err := registry.Invoke(context.Background(), invocation); err == nil {
		t.Fatal("stale extension invocation was accepted")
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

func TestPreparedGenerationDoesNotReplaceActiveUntilCommit(t *testing.T) {
	registry := New(&testAdmission{})
	firstRuntime := &testRuntime{}
	if err := registry.Apply(context.Background(), []Registration{testRegistration(&testFactory{descriptor: testDescriptor(), runtime: firstRuntime})}); err != nil {
		t.Fatal(err)
	}
	first := registry.Active()[0]
	secondRuntime := &testRuntime{}
	prepared, err := registry.Prepare(context.Background(), []Registration{testRegistration(&testFactory{descriptor: testDescriptor(), runtime: secondRuntime})})
	if err != nil {
		t.Fatal(err)
	}
	if active := registry.Active(); len(active) != 1 || active[0].Generation != first.Generation {
		t.Fatalf("prepared generation was published early: %+v", active)
	}
	if err := prepared.Abort(context.Background()); err != nil {
		t.Fatal(err)
	}
	if firstRuntime.stop != 0 || secondRuntime.stop != 1 {
		t.Fatal("abort did not retain prior runtime and clean staged runtime")
	}
}

func TestCommitReturnsCleanupErrorsAfterPublishingFence(t *testing.T) {
	registry := New(&testAdmission{})
	oldRuntime := &testRuntime{stopErr: errors.New("cannot stop")}
	if err := registry.Apply(context.Background(), []Registration{testRegistration(&testFactory{descriptor: testDescriptor(), runtime: oldRuntime})}); err != nil {
		t.Fatal(err)
	}
	prepared, err := registry.Prepare(context.Background(), []Registration{testRegistration(&testFactory{descriptor: testDescriptor(), runtime: &testRuntime{}})})
	if err != nil {
		t.Fatal(err)
	}
	if err := prepared.Commit(context.Background()); err == nil {
		t.Fatal("cleanup error was hidden")
	}
	if active := registry.Active(); len(active) != 1 || active[0].Generation == 1 {
		t.Fatalf("cleanup failure rolled back published fence: %+v", active)
	}
}

func TestActiveProjectsRuntimeHealthRatherThanPublicationHistory(t *testing.T) {
	registry := New(&testAdmission{})
	runtime := &testRuntime{}
	if err := registry.Apply(context.Background(), []Registration{testRegistration(&testFactory{descriptor: testDescriptor(), runtime: runtime})}); err != nil {
		t.Fatal(err)
	}
	if active := registry.Active(); len(active) != 1 || !active[0].Ready {
		t.Fatalf("healthy extension status = %+v", active)
	}
	runtime.healthErr = errors.New("process exited")
	if active := registry.Active(); len(active) != 1 || active[0].Ready {
		t.Fatalf("unhealthy extension remained ready: %+v", active)
	}
}
