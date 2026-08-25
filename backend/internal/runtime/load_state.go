package runtime

import packagekernel "github.com/akive/xallet/backend/kernel"

func loadStateRecordFromState(state State) packagekernel.LoadStateRecord {
	return packagekernel.LoadStateRecord{
		LoadID:           state.LoadID,
		ServiceID:        state.ServiceID,
		BuilderPackageID: state.BuilderPackageID,
		DesiredStatus:    string(state.DesiredStatus),
		Status:           string(state.Status),
		HealthStatus:     string(state.Health.Status),
		UpdatedAt:        state.UpdatedAt,
	}
}

func applyLoadStateRecord(state *State, record packagekernel.LoadStateRecord) {
	state.ServiceID = record.ServiceID
	state.BuilderPackageID = record.BuilderPackageID
	state.DesiredStatus = LoadStatus(record.DesiredStatus)
	state.Status = LoadStatus(record.Status)
	state.Health.Status = HealthStatus(record.HealthStatus)
	state.UpdatedAt = record.UpdatedAt
}

// syncKernelLoadStatesLocked mirrors only the neutral final state into the
// kernel-owned store. Private process, VM, log, and provider diagnostics stay
// in the runtime snapshot and never become part of this boundary.
func (s *Store) syncKernelLoadStatesLocked() error {
	if s.controlPlane == nil {
		return nil
	}
	repository := s.controlPlane.loadStateRepository()
	existing, err := repository.ListLoadStates()
	if err != nil {
		return err
	}
	for _, record := range existing {
		if _, ok := s.states[record.LoadID]; ok {
			continue
		}
		if err := repository.DeleteLoadState(record.LoadID); err != nil {
			return err
		}
	}
	for _, state := range s.states {
		if state.LoadID == "" {
			continue
		}
		record := loadStateRecordFromState(state)
		if err := repository.PutLoadState(record); err != nil {
			return err
		}
	}
	return nil
}

// restoreKernelLoadStates makes the kernel-owned state authoritative for the
// portable lifecycle fields while preserving runtime-private diagnostics from
// the snapshot. Missing rows are backfilled for stores created before this
// boundary existed.
func (s *Store) restoreKernelLoadStates() error {
	if s.controlPlane == nil {
		return nil
	}
	records, err := s.controlPlane.loadStateRepository().ListLoadStates()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range records {
		state, ok := s.states[record.LoadID]
		if !ok {
			continue
		}
		applyLoadStateRecord(&state, record)
		s.states[record.LoadID] = state
	}
	return s.syncKernelLoadStatesLocked()
}
