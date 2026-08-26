package browserprobe

import (
	"errors"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestObserveNormalizesInstalledBrowserManagers(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{
			{ID: "chrome", Name: "Chrome", Paths: []string{"/private/Applications/Chrome.app"}},
			{ID: "firefox", Name: "Firefox", Paths: []string{"firefox"}},
		},
		PathExists: func(path string) bool { return path == "/private/Applications/Chrome.app" },
		LookPath:   func(string) (string, error) { return "", errors.New("not found") },
	})
	observation := probe.Observe()
	if len(observation.Packages) != 1 || observation.Packages[0].ID != "package:manager/browser/chrome" || observation.Packages[0].Kind != "browser" {
		t.Fatalf("unexpected browser observations: %+v", observation.Packages)
	}
	if observation.Packages[0].Status != "available" || !observation.Packages[0].Ready {
		t.Fatalf("unexpected browser readiness: %+v", observation.Packages[0])
	}
}

func TestObserveProjectsKnownBrowserEngineAsBuilder(t *testing.T) {
	probe := New(Config{
		Candidates: []Candidate{{ID: "google-chrome", Name: "Google Chrome", Paths: []string{"chrome"}}},
		LookPath:   func(string) (string, error) { return "/usr/bin/chrome", nil },
	})
	observation := probe.Observe()
	if len(observation.Packages) != 2 {
		t.Fatalf("expected browser Manager and Builder Packages: %+v", observation.Packages)
	}
	var manager, builder *pluginprotocol.PackageObservation
	for i := range observation.Packages {
		switch observation.Packages[i].ID {
		case "package:manager/browser/google-chrome":
			manager = &observation.Packages[i]
		case "package:builder/browser-engine/google-chrome":
			builder = &observation.Packages[i]
		}
	}
	if manager == nil || builder == nil || !containsString(manager.Roles, "manager") || !containsString(builder.Roles, "builder") {
		t.Fatalf("unexpected browser roles: manager=%+v builder=%+v", manager, builder)
	}
	if len(observation.Relations) != 1 || observation.Relations[0].From != manager.ID || observation.Relations[0].To != builder.ID || observation.Relations[0].Kind != "hosts" {
		t.Fatalf("unexpected browser Manager/Builder relation: %+v", observation.Relations)
	}
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
