package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// reconcilePocketSetup converges Manager-owned package setup independently
// from Item Loads. Package state is inventory and preparation state, not a
// schedulable runtime or Load.
func (s *Supervisor) reconcilePocketSetup(ctx context.Context, pocket PocketRecord) error {
	setup := clonePocketSetup(pocket.Setup)
	if len(setup.Managers) == 0 {
		return nil
	}
	adapter := s.packageAdapter
	if adapter == nil {
		adapter = HostPackageAdapter{}
	}
	now := time.Now().UTC()
	if setup.ManagerStates == nil {
		setup.ManagerStates = map[string]PocketManagerState{}
	}
	for managerIndex := range setup.Managers {
		manager := &setup.Managers[managerIndex]
		managerState := PocketManagerState{Status: PocketManagerStateReady, ObservedAt: now}
		for packageIndex := range manager.Packages {
			pkg := &manager.Packages[packageIndex]
			managerState.PackageCount++
			installed, err := adapter.Verify(ctx, manager.ID, pkg.Name, pkg.Binary)
			if err != nil {
				managerState.FailedCount++
				pkg.Status = PocketPackageFailed
				pkg.Message = fmt.Sprintf("verify package %s: %v", pkg.Name, err)
				pkg.ObservedAt = now
				continue
			}
			if installed {
				managerState.InstalledCount++
				pkg.Status = PocketPackageInstalled
				pkg.Message = "package is installed"
				pkg.ObservedAt = now
				continue
			}
			if strings.EqualFold(pkg.Approval, "approved") {
				if err := adapter.Install(ctx, manager.ID, *pkg); err != nil {
					managerState.FailedCount++
					pkg.Status = PocketPackageFailed
					pkg.Message = fmt.Sprintf("install package %s: %v", pkg.Name, err)
					pkg.ObservedAt = now
					continue
				}
				installed, err = adapter.Verify(ctx, manager.ID, pkg.Name, pkg.Binary)
				if err != nil {
					managerState.FailedCount++
					pkg.Status = PocketPackageFailed
					pkg.Message = fmt.Sprintf("verify installed package %s: %v", pkg.Name, err)
				} else if !installed {
					managerState.FailedCount++
					pkg.Status = PocketPackageFailed
					pkg.Message = fmt.Sprintf("package %s installed but binary %s is unavailable", pkg.Name, pkg.Binary)
				} else {
					managerState.InstalledCount++
					pkg.Status = PocketPackageInstalled
					pkg.Message = "package installed"
				}
				pkg.ObservedAt = now
				continue
			}
			pkg.Status = PocketPackageApprovalRequired
			managerState.PendingCount++
			pkg.Message = "package installation requires explicit approval"
			pkg.ObservedAt = now
		}
		switch {
		case managerState.FailedCount > 0:
			managerState.Status = PocketManagerStateFailed
			managerState.Message = "one or more managed packages failed"
		case managerState.PendingCount > 0:
			managerState.Status = PocketManagerStateApprovalRequired
			managerState.Message = "one or more managed packages require approval"
		default:
			managerState.Message = "manager package state is ready"
		}
		setup.ManagerStates[manager.ID] = managerState
	}
	_, err := s.store.SetPocketSetup(pocket.PocketID, setup)
	return err
}
