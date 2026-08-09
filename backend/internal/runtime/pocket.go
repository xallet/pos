package runtime

import "sort"

// Load is the canonical runtime view of an executable unit. The workload
// terminology remains inside the compatibility manifest and state types, but
// callers should reason about a load belonging to a pocket.
type Load struct {
	LoadID        string               `json:"loadId"`
	ServiceID     string               `json:"serviceId"`
	ApplicationID string               `json:"applicationId,omitempty"`
	Manifest      Manifest             `json:"manifest"`
	State         State                `json:"state"`
	Instance      *ApplicationInstance `json:"instance,omitempty"`
}

type PocketRecord struct {
	PocketID      string   `json:"pocketId"`
	ApplicationID string   `json:"applicationId,omitempty"`
	Name          string   `json:"name,omitempty"`
	LoadIDs       []string `json:"loadIds"`
}

// Pocket is the canonical runtime aggregate. A pocket may contain one or
// more loads; legacy runtime manifests currently materialize as singleton
// pockets until application-level grouping is persisted in the store.
type Pocket struct {
	PocketID string `json:"pocketId"`
	Loads    []Load `json:"loads"`
}

type PocketView struct {
	PocketID      string   `json:"pocketId"`
	ApplicationID string   `json:"applicationId,omitempty"`
	Status        string   `json:"status,omitempty"`
	DesiredStatus string   `json:"desiredStatus,omitempty"`
	Message       string   `json:"message,omitempty"`
	Loads         []Load   `json:"loads"`
	Manifest      Manifest `json:"manifest"`
	State         State    `json:"state"`
}

func newPocketView(workload Manifest, state State) PocketView {
	load := newLoadView(workload, state)
	return PocketView{
		PocketID:      workload.ID,
		Status:        string(state.Status),
		DesiredStatus: string(state.DesiredStatus),
		Message:       state.Message,
		Loads:         []Load{load},
		Manifest:      workload,
		State:         state,
	}
}

func newLoadView(workload Manifest, state State) Load {
	return Load{
		LoadID:    workload.ID,
		ServiceID: workload.ServiceID,
		Manifest:  workload,
		State:     state,
	}
}

func newApplicationLoad(applicationID string, instance ApplicationInstance) Load {
	return Load{
		LoadID:        instance.ID,
		ServiceID:     instance.ServiceID,
		ApplicationID: applicationID,
		Instance:      &instance,
	}
}

func (s *Store) ListPocketViews(serviceID string) []PocketView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	views := make([]PocketView, 0, len(s.pockets))
	for _, record := range s.pockets {
		view := PocketView{PocketID: record.PocketID, ApplicationID: record.ApplicationID, Loads: []Load{}}
		if record.ApplicationID != "" {
			if application, ok := s.applications[record.ApplicationID]; ok {
				view.Status = string(application.Status)
				view.DesiredStatus = string(application.Desired)
				view.Message = application.LastError
			}
		}
		for _, loadID := range record.LoadIDs {
			if manifest, ok := s.manifests[loadID]; ok {
				if serviceID != "" && manifest.ServiceID != serviceID {
					continue
				}
				view.Loads = append(view.Loads, newLoadView(manifest, s.states[loadID]))
				continue
			}
			for applicationID, application := range s.applications {
				for _, instance := range application.Instances {
					if instance.ID != loadID || (serviceID != "" && instance.ServiceID != serviceID) {
						continue
					}
					view.Loads = append(view.Loads, newApplicationLoad(applicationID, instance))
				}
			}
		}
		if serviceID != "" && len(view.Loads) == 0 {
			continue
		}
		if len(view.Loads) > 0 {
			view.Manifest = view.Loads[0].Manifest
			view.State = view.Loads[0].State
			if view.Status == "" {
				view.Status = string(view.State.Status)
				view.DesiredStatus = string(view.State.DesiredStatus)
				view.Message = view.State.Message
			}
		}
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].PocketID < views[j].PocketID })
	return views
}

func (s *Store) GetPocketView(pocketID string) (PocketView, bool) {
	for _, view := range s.ListPocketViews("") {
		if view.PocketID == pocketID {
			return view, true
		}
	}
	return PocketView{}, false
}
