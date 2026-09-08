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
	next      uint64
}

type active struct {
	instance Instance
	runtime  Runtime
}

func New(admission Admission) *Registry {
	return &Registry{admission: admission, active: map[string]active{}}
}

// Apply activates every incoming contribution before publishing any of them.
// Required selection behavior belongs in the composition caller; this method
// gives all selected contributions atomic visibility in this host process.
// It never attempts unsafe in-process unloading: callers must not select a
// binding that cannot be replaced live.
func (r *Registry) Apply(ctx context.Context, registrations []Registration) error {
	if r == nil || r.admission == nil {
		return errors.New("extension host admission is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	next, err := r.activateLocked(ctx, registrations)
	if err != nil {
		return err
	}
	old := r.active
	r.active = next
	for id, prior := range old {
		if current, retained := next[id]; retained && current.instance.Generation == prior.instance.Generation {
			continue
		}
		// Old calls are fenced by generation before lifecycle cleanup. A failed
		// cleanup is observable to the caller but cannot reactivate the old one.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		_ = prior.runtime.Drain(cleanup)
		_ = prior.runtime.Stop(cleanup)
		cancel()
	}
	return nil
}

func (r *Registry) activateLocked(ctx context.Context, registrations []Registration) (map[string]active, error) {
	seen := map[string]bool{}
	pending := make([]active, 0, len(registrations))
	for _, registration := range registrations {
		if registration.Factory == nil {
			r.stopPending(ctx, pending)
			return nil, errors.New("extension factory is required")
		}
		descriptor := registration.Factory.Descriptor()
		if err := registration.Selection.ValidateAgainst(descriptor); err != nil {
			r.stopPending(ctx, pending)
			return nil, err
		}
		key := descriptor.ID + ":" + registration.Selection.ContributionID
		if seen[key] {
			r.stopPending(ctx, pending)
			return nil, fmt.Errorf("extension contribution %s is selected more than once", key)
		}
		seen[key] = true
		if err := r.admission.AdmitExtension(ctx, descriptor, registration.Selection); err != nil {
			r.stopPending(ctx, pending)
			return nil, fmt.Errorf("extension %s is not admitted: %w", descriptor.ID, err)
		}
		r.next++
		instance := Instance{ID: fmt.Sprintf("extension-%d", r.next), Generation: r.next, Descriptor: descriptor, Selection: registration.Selection}
		runtime, err := registration.Factory.Activate(ctx, instance)
		if err != nil {
			r.stopPending(ctx, pending)
			return nil, fmt.Errorf("activate extension %s: %w", descriptor.ID, err)
		}
		if runtime == nil {
			r.stopPending(ctx, pending)
			return nil, fmt.Errorf("activate extension %s returned no runtime", descriptor.ID)
		}
		if err := runtime.Health(ctx); err != nil {
			_ = runtime.Stop(context.WithoutCancel(ctx))
			r.stopPending(ctx, pending)
			return nil, fmt.Errorf("extension %s is unhealthy", descriptor.ID)
		}
		pending = append(pending, active{instance: instance, runtime: runtime})
	}
	result := make(map[string]active, len(pending))
	for _, value := range pending {
		key := value.instance.Descriptor.ID + ":" + value.instance.Selection.ContributionID
		result[key] = value
	}
	return result, nil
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
	defer r.mu.Unlock()
	values := make([]Active, 0, len(r.active))
	for _, value := range r.active {
		values = append(values, Active{Instance: value.instance, Ready: true})
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values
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
