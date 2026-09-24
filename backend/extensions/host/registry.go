// Package extensionhost coordinates admitted platform contributions. It does
// not grant authority, own durable state, or inspect Computer Packages.
package extensionhost

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	extension "github.com/akive/xallet/backend/protocol/extension"
)

// Admission is implemented by xalletd's authority boundary. It is called
// before an implementation is initialized and again by the caller before an
// effectful host operation. A descriptor itself never passes admission.
type Admission interface {
	AdmitExtension(context.Context, extension.Descriptor, extension.Selection) error
}

// Factory supplies one execution binding. Native, Go, process, and compiled
// bindings can all implement this contract without changing contributions.
type Factory interface {
	Descriptor() extension.Descriptor
	Activate(context.Context, Instance) (Runtime, error)
}

// Runtime is a loaded implementation. Drain must stop accepting new calls;
// Stop is only used for bindings whose shutdown is actually supported.
type Runtime interface {
	Health(context.Context) error
	Drain(context.Context) error
	Stop(context.Context) error
}

// Invoker is the optional execution capability for a loaded contribution.
// The host owns generation and admission checks; a contribution receives only
// the versioned invocation envelope.
type Invoker interface {
	Runtime
	Invoke(context.Context, extension.Invocation) ([]byte, error)
}

// InvocationGate is installed by the host on runtimes that expose calls to
// another contribution. It keeps the host's active-generation and admission
// checks in front of the concrete runtime.
type InvocationGate func(context.Context, extension.Invocation) ([]byte, error)

type InvocationGateSetter interface {
	SetInvocationGate(InvocationGate)
}

// Instance is host-assigned. Extensions must not select their own identity or
// generation. Generation fences late callbacks after a replacement.
type Instance struct {
	ID         string
	Generation uint64
	Descriptor extension.Descriptor
	Selection  extension.Selection
}

type Registration struct {
	Factory   Factory
	Selection extension.Selection
}

type Active struct {
	Instance
	Ready bool
}

type Registry struct {
	mu        sync.Mutex
	admission Admission
	active    map[string]active
	failures  map[string]string
	prepared  *Prepared
	next      uint64
}

type active struct {
	instance Instance
	runtime  Runtime
}

// Prepared is a healthy but unpublished generation. The caller must either
// Commit it after durable desired-state persistence or Abort it. It keeps the
// prior generation serving throughout persistence.
type Prepared struct {
	registry *Registry
	values   map[string]active
	failures map[string]string
	closed   bool
}

func New(admission Admission) *Registry {
	return &Registry{admission: admission, active: map[string]active{}, failures: map[string]string{}}
}

// Apply activates every incoming contribution before publishing any of them.
// Required selection behavior belongs in the composition caller; this method
// gives all selected contributions atomic visibility in this host process.
// It never attempts unsafe in-process unloading: callers must not select a
// binding that cannot be replaced live.
func (r *Registry) Apply(ctx context.Context, registrations []Registration) error {
	prepared, err := r.Prepare(ctx, registrations)
	if err != nil {
		return err
	}
	return prepared.Commit(ctx)
}

// Prepare admits, activates, and health-checks every candidate contribution
// without making it visible. Only one candidate may be staged at a time.
func (r *Registry) Prepare(ctx context.Context, registrations []Registration) (*Prepared, error) {
	if r == nil || r.admission == nil {
		return nil, errors.New("extension host admission is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.prepared != nil {
		return nil, errors.New("an extension generation is already prepared")
	}
	next, failures, err := r.activateLocked(ctx, registrations)
	if err != nil {
		return nil, err
	}
	prepared := &Prepared{registry: r, values: next, failures: failures}
	r.prepared = prepared
	return prepared, nil
}

// Commit atomically publishes a prepared generation after the caller has
// made its desired selection durable. Replacement cleanup is best-effort and
// reported to the caller without rolling back the already-published fence.
func (p *Prepared) Commit(ctx context.Context) error {
	if p == nil || p.registry == nil {
		return errors.New("prepared extension generation is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r := p.registry
	r.mu.Lock()
	if p.closed || r.prepared != p {
		r.mu.Unlock()
		return errors.New("prepared extension generation is no longer active")
	}
	old := r.active
	r.active = p.values
	r.failures = p.failures
	r.prepared = nil
	p.closed = true
	r.mu.Unlock()
	return r.cleanup(ctx, old, p.values)
}

// Abort discards an unpublished generation and leaves the prior active
// generation untouched.
func (p *Prepared) Abort(ctx context.Context) error {
	if p == nil || p.registry == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r := p.registry
	r.mu.Lock()
	if p.closed || r.prepared != p {
		r.mu.Unlock()
		return nil
	}
	r.prepared = nil
	p.closed = true
	r.mu.Unlock()
	return r.cleanup(ctx, p.values, nil)
}

func (r *Registry) cleanup(ctx context.Context, old, next map[string]active) error {
	var cleanupErrors []error
	for id, prior := range old {
		if current, retained := next[id]; retained && current.instance.Generation == prior.instance.Generation {
			continue
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		if err := prior.runtime.Drain(cleanup); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("drain extension %s: %w", id, err))
		}
		if err := prior.runtime.Stop(cleanup); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("stop extension %s: %w", id, err))
		}
		cancel()
	}
	return errors.Join(cleanupErrors...)
}

func (r *Registry) activateLocked(ctx context.Context, registrations []Registration) (map[string]active, map[string]string, error) {
	seen := map[string]bool{}
	pending := make([]active, 0, len(registrations))
	failures := map[string]string{}
	for _, registration := range registrations {
		keyForFailure := registration.Selection.ImplementationID + ":" + registration.Selection.ContributionID
		if registration.Factory == nil {
			if registration.Selection.Required {
				r.stopPending(ctx, pending)
				return nil, nil, errors.New("extension factory is required")
			}
			failures[keyForFailure] = "extension factory is unavailable"
			continue
		}
		descriptor := registration.Factory.Descriptor()
		if err := registration.Selection.ValidateAgainst(descriptor); err != nil {
			if registration.Selection.Required {
				r.stopPending(ctx, pending)
				return nil, nil, err
			}
			failures[keyForFailure] = "extension selection is invalid"
			continue
		}
		key := descriptor.ID + ":" + registration.Selection.ContributionID
		if seen[key] {
			r.stopPending(ctx, pending)
			return nil, nil, fmt.Errorf("extension contribution %s is selected more than once", key)
		}
		seen[key] = true
		if err := r.admission.AdmitExtension(ctx, descriptor, registration.Selection); err != nil {
			if registration.Selection.Required {
				r.stopPending(ctx, pending)
				return nil, nil, fmt.Errorf("extension %s is not admitted: %w", descriptor.ID, err)
			}
			failures[key] = "extension is not admitted"
			continue
		}
		r.next++
		instance := Instance{ID: fmt.Sprintf("extension-%d", r.next), Generation: r.next, Descriptor: descriptor, Selection: registration.Selection}
		runtime, err := registration.Factory.Activate(ctx, instance)
		if err != nil {
			if registration.Selection.Required {
				r.stopPending(ctx, pending)
				return nil, nil, fmt.Errorf("activate extension %s: %w", descriptor.ID, err)
			}
			failures[key] = "extension activation failed"
			continue
		}
		if runtime == nil {
			if registration.Selection.Required {
				r.stopPending(ctx, pending)
				return nil, nil, fmt.Errorf("activate extension %s returned no runtime", descriptor.ID)
			}
			failures[key] = "extension returned no runtime"
			continue
		}
		if gated, ok := runtime.(InvocationGateSetter); ok {
			gated.SetInvocationGate(r.Invoke)
		}
		if err := runtime.Health(ctx); err != nil {
			_ = runtime.Stop(context.WithoutCancel(ctx))
			if registration.Selection.Required {
				r.stopPending(ctx, pending)
				return nil, nil, fmt.Errorf("extension %s is unhealthy", descriptor.ID)
			}
			failures[key] = "extension health check failed"
			continue
		}
		pending = append(pending, active{instance: instance, runtime: runtime})
	}
	result := make(map[string]active, len(pending))
	for _, value := range pending {
		key := value.instance.Descriptor.ID + ":" + value.instance.Selection.ContributionID
		result[key] = value
	}
	return result, failures, nil
}

func (r *Registry) stopPending(ctx context.Context, values []active) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	for _, value := range values {
		_ = value.runtime.Drain(cleanup)
		_ = value.runtime.Stop(cleanup)
	}
}

// Active returns host-generated state only. It intentionally does not expose
// arbitrary extension metadata, config, handles, or requested secrets.
func (r *Registry) Active() []Active {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	values := make([]active, 0, len(r.active))
	for _, value := range r.active {
		values = append(values, value)
	}
	r.mu.Unlock()
	projected := make([]Active, 0, len(values))
	for _, value := range values {
		health, cancel := context.WithTimeout(context.Background(), time.Second)
		err := value.runtime.Health(health)
		cancel()
		projected = append(projected, Active{Instance: value.instance, Ready: err == nil})
	}
	sort.Slice(projected, func(i, j int) bool { return projected[i].ID < projected[j].ID })
	return projected
}

// RuntimeFor returns a host-owned runtime only to the extension host that
// published it. It is not a general extension-to-extension discovery API.
func (r *Registry) RuntimeFor(implementationID, contributionID string) (Runtime, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	active, found := r.active[implementationID+":"+contributionID]
	if !found {
		return nil, false
	}
	return active.runtime, true
}

// Failures returns safe activation reasons for selected optional
// contributions. It intentionally contains no paths, configuration, secrets,
// or provider diagnostics.
func (r *Registry) Failures() map[string]string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make(map[string]string, len(r.failures))
	for key, value := range r.failures {
		result[key] = value
	}
	return result
}

// Invoke routes a contribution call only to the currently published instance.
// It re-runs admission at the effect boundary so revocation or policy changes
// cannot be bypassed by retaining an old runtime reference.
func (r *Registry) Invoke(ctx context.Context, invocation extension.Invocation) ([]byte, error) {
	if r == nil || r.admission == nil {
		return nil, errors.New("extension host is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := invocation.Validate(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	var selected active
	found := false
	for _, value := range r.active {
		if value.instance.ID == invocation.InstanceID && value.instance.Generation == invocation.Generation && value.instance.Selection.ContributionID == invocation.ContributionID {
			selected = value
			found = true
			break
		}
	}
	r.mu.Unlock()
	if !found {
		return nil, errors.New("extension invocation is not from the active generation")
	}
	if err := r.admission.AdmitExtension(ctx, selected.instance.Descriptor, selected.instance.Selection); err != nil {
		return nil, fmt.Errorf("extension invocation is not admitted: %w", err)
	}
	invoker, ok := selected.runtime.(Invoker)
	if !ok {
		return nil, errors.New("extension contribution does not support invocation")
	}
	return invoker.Invoke(ctx, invocation)
}

// Accepts reports whether an invocation belongs to the active generation.
// Callers must use it before accepting callbacks or effectful results.
func (r *Registry) Accepts(invocation extension.Invocation) bool {
	if r == nil || invocation.Validate() != nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, active := range r.active {
		if active.instance.ID == invocation.InstanceID && active.instance.Generation == invocation.Generation && active.instance.Selection.ContributionID == invocation.ContributionID {
			return true
		}
	}
	return false
}
