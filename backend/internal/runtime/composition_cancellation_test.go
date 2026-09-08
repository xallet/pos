package runtime

import (
	"context"
	"errors"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type cancelOnStopPackage struct {
	*recordingLifecyclePackage
	cancel context.CancelFunc
}

func (p *cancelOnStopPackage) Stop(context.Context) error {
	p.stopCall++
	p.cancel()
	return nil
}

func TestCompositionCancellationDoesNotAcceptNewSelection(t *testing.T) {
	for _, before := range []bool{true, false} {
		t.Run(map[bool]string{true: "before activation", false: "during activation"}[before], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
			old := &cancelOnStopPackage{recordingLifecyclePackage: &recordingLifecyclePackage{IDValue: "old"}, cancel: cancel}
			s.SetPlugin(old)
			manifest := PluginManifest{ID: "old", Version: "0.1.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth}}
			s.activePluginManifests = map[string]PluginManifest{"old": manifest}
			if before {
				cancel()
			}
			accepted := false
			err := s.applyPluginComposition(ctx, nil, func() error { accepted = true; return nil })
			if !errors.Is(err, context.Canceled) || accepted {
				t.Fatalf("cancelled composition accepted=%v, error=%v", accepted, err)
			}
			wantStops := 1
			if before {
				wantStops = 0
			}
			current, found := s.plugins.Get("old")
			if !found || current != old || old.stopCall != wantStops {
				t.Fatalf("old Package not retained/restored: found=%v, stops=%d", found, old.stopCall)
			}
			active := s.ActivePluginManifests()
			if len(active) != 1 || active[0].ID != "old" {
				t.Fatalf("cancelled selection survived: %+v", active)
			}
		})
	}
}
