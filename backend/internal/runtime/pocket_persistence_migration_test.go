package runtime

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

func TestNormalizePersistedPocketRecordMigratesRetiredLayerItems(t *testing.T) {
	processLoadID := "11111111-1111-4111-8111-111111111111"
	containerLoadID := "22222222-2222-4222-8222-222222222222"
	virtualizerLoadID := "33333333-3333-4333-8333-333333333333"
	manifests := map[string]Manifest{
		processLoadID:     {ID: processLoadID, ServiceID: "script", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverProcess}}}},
		containerLoadID:   {ID: containerLoadID, ServiceID: "api", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI}}}},
		virtualizerLoadID: {ID: virtualizerLoadID, ServiceID: "guest", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverVirtualMachine}}}},
	}
	pocket := normalizePersistedPocketRecord(PocketRecord{
		PocketID: "44444444-4444-4444-8444-444444444444",
		Items: []PocketItem{
			{ID: "script", Kind: "layer", LoadIDs: []string{processLoadID}},
			{ID: "api", Kind: "layer", LoadIDs: []string{containerLoadID}},
			{ID: "guest", Kind: "layer", LoadIDs: []string{virtualizerLoadID}},
			{ID: "unknown", Kind: "layer"},
		},
	}, manifests)

	want := []PocketItemKind{PocketItemWorker, PocketItemContainer, PocketItemVirtualizer, PocketItemWorker}
	for index, item := range pocket.Items {
		if item.Kind != want[index] || item.Group != PocketItemGroupEdge || item.Materialization != PocketItemMaterializesLoad {
			t.Fatalf("Item %q was not migrated semantically: %+v", item.ID, item)
		}
	}
}

func TestPocketRecordMigratesApplicationBindingWithoutRepersistingIt(t *testing.T) {
	var record PocketRecord
	if err := json.Unmarshal([]byte(`{"pocketId":"44444444-4444-4444-8444-444444444444","applicationId":"legacy-controller","items":[],"loadIds":[]}`), &record); err != nil {
		t.Fatal(err)
	}
	if record.ApplicationID != "legacy-controller" {
		t.Fatalf("historical provider binding was not loaded: %+v", record)
	}
	body, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "applicationId") || strings.Contains(string(body), "legacy-controller") {
		t.Fatalf("private historical provider binding was repersisted: %s", body)
	}

	providers := map[string]PocketRuntimeRecord{
		"legacy-controller": {ID: "legacy-controller", Plan: PocketPlan{Items: []PlannedItem{{PocketID: record.PocketID}}}},
	}
	if binding := persistedPocketProviderBinding(record.PocketID, providers); binding != "legacy-controller" {
		t.Fatalf("provider binding was not reconstructed from canonical Pocket ID: %q", binding)
	}
}

func TestV1PocketProjectionRemovesRetiredApplicationAndLayerFields(t *testing.T) {
	legacyItem := PocketItem{
		ID: "script", Kind: "layer", Configuration: map[string]any{"applicationId": "legacy-app"},
	}
	legacyLoad := Load{
		LoadID: "55555555-5555-4555-8555-555555555555", PocketID: "66666666-6666-4666-8666-666666666666",
		ItemID: "script", Kind: "layer", ApplicationID: "legacy-app",
		Spec:        LoadSpec{LoadID: "55555555-5555-4555-8555-555555555555", PocketID: "66666666-6666-4666-8666-666666666666", ItemID: "script", Kind: "layer", Configuration: map[string]any{"applicationId": "legacy-app"}},
		Observation: LoadObservation{LoadID: "55555555-5555-4555-8555-555555555555", PocketID: "66666666-6666-4666-8666-666666666666", ItemID: "script", Kind: "layer", ObservedAt: time.Now().UTC()},
	}
	projection, err := v1PocketFromRuntime(PocketView{
		PocketID: "66666666-6666-4666-8666-666666666666", ApplicationID: "legacy-app",
		Items: []PocketItem{legacyItem}, Loads: []Load{legacyLoad},
	}, PocketHealthView{PocketID: "66666666-6666-4666-8666-666666666666"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(projection)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "applicationId") || strings.Contains(string(body), `"kind":"layer"`) {
		t.Fatalf("v1 projection exposed retired Pocket fields: %s", body)
	}
	if len(projection.Loads) != 1 || projection.Loads[0].Kind != string(PocketItemWorker) {
		t.Fatalf("legacy Load was not projected as a Worker: %+v", projection.Loads)
	}
	var item map[string]any
	if err := json.Unmarshal(projection.Items[0], &item); err != nil {
		t.Fatal(err)
	}
	if item["kind"] != string(PocketItemWorker) {
		t.Fatalf("legacy Item was not projected as a Worker: %+v", item)
	}

	decoder := json.NewDecoder(strings.NewReader(`{"name":"invalid","applicationId":"legacy-app","items":[]}`))
	decoder.DisallowUnknownFields()
	var input httpinterface.V1PocketInput
	if err := decoder.Decode(&input); err == nil {
		t.Fatal("v1 Pocket input must reject the retired applicationId field")
	}
}
