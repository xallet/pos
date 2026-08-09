package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestDiskViewsIncludeApplicationVolumesAcrossRestart verifies the D0 view
// mapping: an ApplicationVolume surfaces as a read-only Disk view, is listed by
// GET /api/disks, and survives a daemon restart through the persisted store.
func TestDiskViewsIncludeApplicationVolumesAcrossRestart(t *testing.T) {
	root := t.TempDir()
	store, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), DefaultStatePath(root), StateBackendFS)
	if err != nil {
		t.Fatalf("persistent store: %v", err)
	}
	controller := NewApplicationController(store, NewContainerEngineRegistry())
	controller.SetRoot(root)

	spec := ApplicationSpec{
		Name: "view-volume",
		Volumes: map[string]ApplicationVolumeSpec{
			"data": {Driver: "xallet-local", Scope: "host", Access: "single-writer", Lifecycle: "retain"},
		},
		Services: map[string]ApplicationService{
			"api": {
				Image: "example/api:1", PullPolicy: "never",
				Mounts:    []ApplicationVolumeMount{{Volume: "data", Target: "/data"}},
				Extension: ApplicationServiceExtension{Engine: EnginePlacement{Pin: EngineDocker}},
			},
		},
	}
	plan, err := (ApplicationPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.SaveApplication(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	volumeID := record.Volumes[0].ID

	supervisor := NewSupervisor(root, HostDesktop, store, &fakeRunner{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)

	// The volume must be observable as a Disk view through the API.
	req := httptest.NewRequest(http.MethodGet, "/api/disks", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 listing disk views, got %d: %s", res.Code, res.Body.String())
	}
	var body struct {
		Disks []DiskRecord `json:"disks"`
	}
	if err := decodeJSONBody(res, &body); err != nil {
		t.Fatalf("decode disk views: %v", err)
	}
	var view *DiskRecord
	for index := range body.Disks {
		if body.Disks[index].ID == volumeID {
			view = &body.Disks[index]
			break
		}
	}
	if view == nil {
		t.Fatalf("expected ApplicationVolume %s to appear among disk views, got %v", volumeID, body.Disks)
	}
	if view.Format != "application" || view.Source != "workload" {
		t.Fatalf("unexpected volume view %+v", view)
	}

	// The single volume is also fetchable as an individual disk view by id.
	req = httptest.NewRequest(http.MethodGet, "/api/disks/"+volumeID, nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 fetching volume view, got %d: %s", res.Code, res.Body.String())
	}

	// Restart the daemon (reopen the store) and confirm the view regenerates.
	restored, err := NewPersistentStore(HostDesktop, NewCatalog(nil), DefaultStatePath(root))
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	restoredSupervisor := NewSupervisor(root, HostDesktop, restored, &fakeRunner{})
	found := false
	for _, disk := range restoredSupervisor.ListDiskViews() {
		if disk.ID == volumeID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("volume view did not survive restart for %s", volumeID)
	}
}

func decodeJSONBody(res *httptest.ResponseRecorder, out any) error {
	return json.NewDecoder(res.Body).Decode(out)
}
