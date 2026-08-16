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
	for managerIndex := range setup.Managers {
		manager := &setup.Managers[managerIndex]
		for packageIndex := range manager.Packages {
			pkg := &manager.Packages[packageIndex]
			installed, err := adapter.Verify(ctx, manager.ID, pkg.Name, pkg.Binary)
			if err != nil {
				pkg.Status = PocketPackageFailed
				pkg.Message = fmt.Sprintf("verify package %s: %v", pkg.Name, err)
				pkg.ObservedAt = now
				continue
			}
			if installed {
				pkg.Status = PocketPackageInstalled
				pkg.Message = "package is installed"
				pkg.ObservedAt = now
				continue
			}
			if strings.EqualFold(pkg.Approval, "approved") {
				if err := adapter.Install(ctx, manager.ID, pkg.Name); err != nil {
					pkg.Status = PocketPackageFailed
					pkg.Message = fmt.Sprintf("install package %s: %v", pkg.Name, err)
					pkg.ObservedAt = now
					continue
				}
				installed, err = adapter.Verify(ctx, manager.ID, pkg.Name, pkg.Binary)
				if err != nil {
					pkg.Status = PocketPackageFailed
					pkg.Message = fmt.Sprintf("verify installed package %s: %v", pkg.Name, err)
				} else if !installed {
					pkg.Status = PocketPackageFailed
					pkg.Message = fmt.Sprintf("package %s installed but binary %s is unavailable", pkg.Name, pkg.Binary)
				} else {
					pkg.Status = PocketPackageInstalled
					pkg.Message = "package installed"
				}
				pkg.ObservedAt = now
				continue
			}
			pkg.Status = PocketPackageApprovalRequired
			pkg.Message = "package installation requires explicit approval"
			pkg.ObservedAt = now
		}
	}
	_, err := s.store.SetPocketSetup(pocket.PocketID, setup)
	return err
}
