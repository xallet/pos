package runtime

import (
	"fmt"
	"strings"
)

// ParseVMAdapters converts an advanced-configuration adapter list (comma
// separated hypervisor names) into typed values. Unknown entries are rejected
// so a typo fails loudly at startup instead of silently disabling a backend.
func ParseVMAdapters(value string) ([]VMHypervisor, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	seen := map[VMHypervisor]bool{}
	adapters := make([]VMHypervisor, 0, 4)
	for _, part := range strings.Split(value, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		hypervisor := VMHypervisor(name)
		switch hypervisor {
		case HypervisorQEMU, HypervisorVirtualization, HypervisorUTM, HypervisorDeployCommand:
		default:
			return nil, fmt.Errorf("unknown vm adapter %q", part)
		}
		if seen[hypervisor] {
			continue
		}
		seen[hypervisor] = true
		adapters = append(adapters, hypervisor)
	}
	return adapters, nil
}

// newVirtualMachineAdapter returns the in-process hypervisor adapter for a
// requested hypervisor. External hypervisors (deploy-command, utm) that own a
// guest through a one-shot command have no supervised adapter and return not
// found, so advanced configuration can request them without reserving a slot.
// vz is only available when the darwin+cgo Virtualization binding is compiled.
func newVirtualMachineAdapter(hypervisor VMHypervisor) (VirtualMachineManager, bool) {
	switch hypervisor {
	case HypervisorQEMU:
		return NewQEMUManager(nil), true
	case HypervisorVirtualization:
		return newVZVirtualMachineAdapter()
	default:
		return nil, false
	}
}
