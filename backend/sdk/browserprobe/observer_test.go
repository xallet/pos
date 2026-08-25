package browserprobe

import (
	"errors"
	"testing"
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
