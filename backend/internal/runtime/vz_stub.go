//go:build !darwin || !cgo

package runtime

// newVZVirtualMachineAdapter reports that the Apple Virtualization.framework
// binding is not part of this build. vz workloads are therefore surfaced by the
// reconciler as unsupported on this host.
func newVZVirtualMachineAdapter() (VirtualMachineManager, bool) {
	return nil, false
}
