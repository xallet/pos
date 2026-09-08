// Package httpbinding adapts existing HTTP interface implementations to the
// platform-extension contribution contract. It does not own xalletd's public
// listener, authentication, CORS, approval, or audit middleware.
package httpbinding

import (
	"context"
	"fmt"

	host "github.com/akive/xallet/backend/extensions/host"
	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	extension "github.com/akive/xallet/backend/protocol/extension"
)

const ContributionID = "http-routes"

// Factory is a binding-specific adapter around an existing HTTP Plugin. The
// caller declares whether this implementation was compiled in or reached via
// a process binding; that mode is verified rather than inferred or downgraded.
type Factory struct {
	implementationID string
	mode             extension.Mode
	plugin           httpinterface.Plugin
}

func New(implementationID string, mode extension.Mode, plugin httpinterface.Plugin) (*Factory, error) {
	if plugin == nil {
		return nil, fmt.Errorf("HTTP extension plugin is required")
	}
	descriptor := extensionDescriptor(implementationID, mode, plugin)
	if err := descriptor.Validate(); err != nil {
		return nil, err
	}
	return &Factory{implementationID: implementationID, mode: mode, plugin: plugin}, nil
}

func (f *Factory) Descriptor() extension.Descriptor {
	if f == nil {
		return extension.Descriptor{}
	}
	return extensionDescriptor(f.implementationID, f.mode, f.plugin)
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

func extensionDescriptor(id string, mode extension.Mode, plugin httpinterface.Plugin) extension.Descriptor {
	version := "1"
	if plugin != nil && plugin.Descriptor().Version != "" {
		version = plugin.Descriptor().Version
	}
	return extension.Descriptor{
		Protocol: extension.Version, ID: id, Version: version, Modes: []extension.Mode{mode},
		Contributions: []extension.Contribution{{
			ID: ContributionID, Point: extension.PointAPIInterface, ContractVersion: extension.Version,
			HostOperations: []string{"interface.http"},
		}},
	}
}

type runtime struct{ plugin httpinterface.Plugin }

func (r *runtime) Health(context.Context) error { return nil }
func (r *runtime) Drain(context.Context) error  { return nil }
func (r *runtime) Stop(context.Context) error   { return nil }
func (r *runtime) Plugin() httpinterface.Plugin { return r.plugin }

var _ host.Factory = (*Factory)(nil)
