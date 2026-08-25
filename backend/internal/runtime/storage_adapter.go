package runtime

import (
	"context"
	"errors"

	"github.com/akive/xallet/backend/sdk/filesystemvolume"
)

// LocalXSI is the runtime-facing host-local storage boundary. The filesystem
// mechanics live in the public SDK so the kernel retains only provider
// selection and the XSI contract.
type LocalXSI = filesystemvolume.Provider

var _ XSI = LocalXSI{}

type unavailableLocalXSI struct{}

func (unavailableLocalXSI) EnsureVolume(context.Context, string, map[string]string) error {
	return errors.New("filesystem volume Organizer Package is unavailable")
}

func (unavailableLocalXSI) RemoveVolume(context.Context, string) error {
	return errors.New("filesystem volume Organizer Package is unavailable")
}
