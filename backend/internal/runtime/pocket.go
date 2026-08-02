package runtime

type PocketView struct {
	PocketID string   `json:"pocketId"`
	Manifest Manifest `json:"manifest"`
	State    State    `json:"state"`
}

func newPocketView(workload Manifest, state State) PocketView {
	return PocketView{
		PocketID: workload.ID,
		Manifest: workload,
		State:    state,
	}
}
