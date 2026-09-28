// Package httpbinding adapts existing HTTP interface implementations to the
// platform-extension contribution contract. It does not own xalletd's public
// listener, authentication, CORS, approval, or audit middleware.
package httpbinding

import (
	"context"
	"fmt"

	host "github.com/xallet/xallet/extensions/host"
	httpinterface "github.com/xallet/xallet/interfaces/http"
	extension "github.com/xallet/xallet/protocol/extension"
)

const ContributionID = "http-routes"

// Factory is a binding-specific adapter around an existing HTTP Plugin. The
// caller declares whether this implementation was compiled in or reached via
// a process binding; that mode is verified rather than inferred or downgraded.
type Factory struct {
	descriptor extension.Descriptor
	plugin     httpinterface.Plugin
}

func New(descriptor extension.Descriptor, plugin httpinterface.Plugin) (*Factory, error) {
	if plugin == nil {
		return nil, fmt.Errorf("HTTP extension plugin is required")
	}
	if err := descriptor.Validate(); err != nil {
		return nil, err
	}
	if plugin.Descriptor().Version != descriptor.Version {
		return nil, fmt.Errorf("HTTP extension version must match its declared implementation")
	}
	return &Factory{descriptor: descriptor, plugin: plugin}, nil
}

func (f *Factory) Descriptor() extension.Descriptor {
	if f == nil {
		return extension.Descriptor{}
	}
	return f.descriptor
}

// Plugin exposes the declarative HTTP mount before activation. The runtime
// host uses it to reserve and validate public routes before it initializes an
// extension, so a route conflict cannot leave a partially activated candidate.
func (f *Factory) Plugin() httpinterface.Plugin {
	if f == nil {
		return nil
	}
	return f.plugin
}

func (f *Factory) Activate(_ context.Context, instance host.Instance) (host.Runtime, error) {
	if f == nil || f.plugin == nil {
		return nil, fmt.Errorf("HTTP extension plugin is unavailable")
	}
	if err := instance.Selection.ValidateAgainst(f.Descriptor()); err != nil {
		return nil, err
	}
	return &runtime{plugin: f.plugin}, nil
}

type runtime struct{ plugin httpinterface.Plugin }

func (r *runtime) Health(context.Context) error { return nil }
func (r *runtime) Drain(context.Context) error  { return nil }
func (r *runtime) Stop(context.Context) error   { return nil }
func (r *runtime) Plugin() httpinterface.Plugin { return r.plugin }

var _ host.Factory = (*Factory)(nil)
