package runtime

// DiskCreateRequest is the body for creating a managed disk.
//
// The HTTP shape is decoded by the storage interface Package. Keeping these
// types in the runtime package lets the kernel source share the same typed
// operation inputs without owning HTTP parsing.
type DiskCreateRequest struct {
	Name      string        `json:"name"`
	Size      string        `json:"size"`
	Placement DiskPlacement `json:"placement"`
}

type diskSnapshotRequest struct {
	Name      string `json:"name"`
	Retention int    `json:"retention"`
}

type diskAttachRequest struct {
	LoadID string `json:"loadId"`
	Target string `json:"target,omitempty"`
}

type diskResizeRequest struct {
	Size string `json:"size"`
}

type driveMountRequest struct {
	GrantID string `json:"grantId,omitempty"`
}
