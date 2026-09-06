package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type storageDeviceInterfaceSource struct{ server *Server }

func (source storageDeviceInterfaceSource) ExecuteStorageDevice(ctx context.Context, request httpinterface.StorageDeviceRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.supervisor == nil {
		return httpinterface.InterfaceResponse{}, errors.New("storage device source unavailable")
	}
	if request.Resource == "disks" {
		return source.executeDisk(ctx, request)
	}
	return source.executeDrive(ctx, request)
}

func (source storageDeviceInterfaceSource) executeDisk(ctx context.Context, request httpinterface.StorageDeviceRequest) (httpinterface.InterfaceResponse, error) {
	supervisor := source.server.supervisor
	switch request.Action {
	case "list":
		return storageDeviceJSON(http.StatusOK, map[string]any{"disks": supervisor.ListDiskViews()})
	case "create":
		var input DiskCreateRequest
		if err := decodeStorageDevicePayload(request.Body, &input); err != nil {
			return storageDeviceError(http.StatusBadRequest, "invalid disk request"), nil
		}
		disk, err := supervisor.CreateDisk(ctx, input.Name, input.Size, input.Placement)
		if err != nil {
			return diskSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusCreated, map[string]any{"disk": disk})
	case "get":
		disk, err := supervisor.GetDiskView(request.ID)
		if err != nil {
			return diskSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"disk": disk})
	case "delete":
		if err := supervisor.DeleteDisk(ctx, request.ID); err != nil {
			return diskSourceError(err), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
	case "list-snapshots":
		values, err := supervisor.ListDiskSnapshots(ctx, request.ID)
		if err != nil {
			return diskSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"snapshots": values})
	case "create-snapshot":
		var input diskSnapshotRequest
		if err := decodeStorageDevicePayload(request.Body, &input); err != nil || input.Name == "" {
			return storageDeviceError(http.StatusBadRequest, "snapshot name is required"), nil
		}
		if err := supervisor.CreateDiskSnapshot(ctx, request.ID, input.Name, input.Retention); err != nil {
			return diskSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusCreated, map[string]any{"snapshot": input.Name})
	case "restore-snapshot":
		if err := supervisor.RestoreDiskSnapshot(ctx, request.ID, request.Name); err != nil {
			return diskSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"restored": request.Name})
	case "attach", "detach":
		var input diskAttachRequest
		if err := decodeStorageDevicePayload(request.Body, &input); err != nil {
			return storageDeviceError(http.StatusBadRequest, "invalid disk attachment request"), nil
		}
		var err error
		if request.Action == "attach" {
			if input.LoadID == "" {
				return storageDeviceError(http.StatusBadRequest, "loadId is required"), nil
			}
			err = supervisor.AttachDisk(ctx, request.ID, input.LoadID, input.Target)
		} else {
			err = supervisor.DetachDisk(ctx, request.ID, input.LoadID)
		}
		if err != nil {
			return diskSourceError(err), nil
		}
		disk, err := supervisor.GetDisk(request.ID)
		if err != nil {
			return diskSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"disk": disk})
	case "resize":
		var input diskResizeRequest
		if err := decodeStorageDevicePayload(request.Body, &input); err != nil {
			return storageDeviceError(http.StatusBadRequest, "invalid resize request"), nil
		}
		if err := supervisor.ResizeDisk(ctx, request.ID, input.Size); err != nil {
			return diskSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"resized": input.Size})
	case "mount":
		var input driveMountRequest
		if err := decodeStorageDevicePayload(request.Body, &input); err != nil {
			return storageDeviceError(http.StatusBadRequest, "invalid mount request"), nil
		}
		mount, err := supervisor.MountDriveDisk(ctx, request.ID, input.GrantID)
		if err != nil {
			return driveMountSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"driveMount": mount})
	case "unmount":
		mount, err := supervisor.UnmountDriveDisk(ctx, request.ID)
		if err != nil {
			return driveMountSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"driveMount": mount})
	default:
		return storageDeviceError(http.StatusNotFound, "disk operation not found"), nil
	}
}

func (source storageDeviceInterfaceSource) executeDrive(ctx context.Context, request httpinterface.StorageDeviceRequest) (httpinterface.InterfaceResponse, error) {
	supervisor := source.server.supervisor
	switch request.Action {
	case "list":
		return storageDeviceJSON(http.StatusOK, map[string]any{"drives": supervisor.ListDrives()})
	case "create":
		var input driveCreateRequest
		if err := decodeStorageDevicePayload(request.Body, &input); err != nil {
			return storageDeviceError(http.StatusBadRequest, "invalid drive request"), nil
		}
		drive, err := supervisor.CreateDrive(ctx, input.Provider, input.Name, input.RootFolder, input.SecretRef, input.Capabilities)
		if err != nil {
			return storageDeviceError(http.StatusBadRequest, err.Error()), nil
		}
		return storageDeviceJSON(http.StatusCreated, map[string]any{"drive": drive})
	case "get":
		drive, err := supervisor.GetDrive(request.ID)
		if err != nil {
			return driveSourceError(err), nil
		}
		return storageDeviceJSON(http.StatusOK, map[string]any{"drive": drive})
	case "delete":
		if err := supervisor.DeleteDrive(ctx, request.ID); err != nil {
			return driveSourceError(err), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
	default:
		return storageDeviceError(http.StatusNotFound, "drive operation not found"), nil
	}
}

func decodeStorageDevicePayload(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func storageDeviceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func storageDeviceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

func diskSourceError(err error) httpinterface.InterfaceResponse {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrDiskNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrDiskInUse):
		status = http.StatusConflict
	case errors.Is(err, ErrDiskUnsupported):
		status = http.StatusUnprocessableEntity
	}
	return storageDeviceError(status, err.Error())
}

func driveSourceError(err error) httpinterface.InterfaceResponse {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrDriveNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrDriveInUse):
		status = http.StatusConflict
	}
	return storageDeviceError(status, err.Error())
}

func driveMountSourceError(err error) httpinterface.InterfaceResponse {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrDriveMountNotFound), errors.Is(err, ErrDriveNotMounted):
		status = http.StatusNotFound
	case errors.Is(err, ErrDriveMountActive):
		status = http.StatusConflict
	case errors.Is(err, ErrDriveMountUnsupported), errors.Is(err, ErrDiskUnsupported):
		status = http.StatusUnprocessableEntity
	}
	return storageDeviceError(status, err.Error())
}

var _ httpinterface.StorageDeviceSource = storageDeviceInterfaceSource{}
