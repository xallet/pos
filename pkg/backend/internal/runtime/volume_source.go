package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/xallet/xallet/interfaces/http"
)

type volumeInterfaceSource struct{ server *Server }

func (source volumeInterfaceSource) ListVolumes(_ context.Context, applicationID string) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.pocketController == nil {
		return httpinterface.InterfaceResponse{}, errors.New("volume source unavailable")
	}
	volumes, err := source.server.pocketController.VolumeViews(applicationID)
	if err != nil {
		return volumeSourceError(http.StatusInternalServerError, err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"volumes": volumes})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source volumeInterfaceSource) ExecuteVolume(ctx context.Context, request httpinterface.VolumeOperationRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.pocketController == nil {
		return httpinterface.InterfaceResponse{}, errors.New("volume source unavailable")
	}
	controller := source.server.pocketController
	switch request.Action {
	case "get":
		value, err := controller.VolumeView(request.VolumeID)
		if err != nil {
			return volumeMutationError(err), nil
		}
		return volumeSourceJSON(http.StatusOK, value)
	case "delete":
		value, err := controller.DeleteVolume(ctx, request.VolumeID)
		if err != nil {
			return volumeMutationError(err), nil
		}
		return volumeSourceJSON(http.StatusOK, value)
	case "list-snapshots":
		value, err := controller.VolumeSnapshots(request.VolumeID)
		return source.volumeSnapshotResult(value, err)
	case "create-snapshot":
		value, err := controller.CreateVolumeSnapshot(ctx, request.VolumeID)
		return source.volumeSnapshotResult(value, err)
	case "import-snapshot":
		var input PocketVolumeSnapshotImportInput
		if err := decodeVolumePayload(request.Body, &input); err != nil {
			return volumeSourceError(http.StatusBadRequest, "invalid volume snapshot import payload"), nil
		}
		value, err := controller.ImportVolumeSnapshot(ctx, request.VolumeID, input)
		return source.volumeSnapshotResult(value, err)
	case "restore-snapshot":
		value, err := controller.RestoreVolumeSnapshot(ctx, request.VolumeID, request.SnapshotID)
		return source.volumeSnapshotResult(value, err)
	case "list-handoffs":
		value, err := controller.VolumeSnapshotHandoffs(request.VolumeID, request.SnapshotID)
		return source.volumeSnapshotResult(value, err)
	case "request-handoff":
		var input PocketVolumeSnapshotHandoffInput
		if err := decodeVolumePayload(request.Body, &input); err != nil {
			return volumeSourceError(http.StatusBadRequest, "invalid volume snapshot handoff payload"), nil
		}
		value, err := controller.RequestVolumeSnapshotHandoff(ctx, request.VolumeID, request.SnapshotID, input)
		return source.volumeSnapshotResult(value, err)
	case "cancel-handoff":
		value, err := controller.CancelVolumeSnapshotHandoff(ctx, request.VolumeID, request.SnapshotID, request.HandoffID)
		return source.volumeSnapshotResult(value, err)
	case "confirm-handoff":
		var input PocketVolumeSnapshotHandoffReceipt
		if err := decodeVolumePayload(request.Body, &input); err != nil {
			return volumeSourceError(http.StatusBadRequest, "invalid volume snapshot receipt"), nil
		}
		value, err := controller.ConfirmVolumeSnapshotHandoff(ctx, request.VolumeID, request.SnapshotID, request.HandoffID, input)
		return source.volumeSnapshotResult(value, err)
	case "attest-handoff":
		var input PocketVolumeSnapshotHandoffAttestationInput
		if err := decodeVolumePayload(request.Body, &input); err != nil {
			return volumeSourceError(http.StatusBadRequest, "invalid volume snapshot attestation"), nil
		}
		value, err := source.server.acceptVolumeSnapshotHandoffAttestation(ctx, request.VolumeID, request.SnapshotID, request.HandoffID, input)
		return source.volumeSnapshotResult(value, err)
	case "submit-handoff-attestation":
		control, ok := source.server.routing()
		if !ok {
			return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
		}
		var input PocketVolumeSnapshotHandoffSubmitInput
		if err := decodeVolumePayload(request.Body, &input); err != nil {
			return volumeSourceError(http.StatusBadRequest, "invalid volume snapshot handoff attestation"), nil
		}
		value, err := control.SubmitVolumeSnapshotHandoffAttestation(ctx, request.VolumeID, input)
		return source.volumeSnapshotResult(value, err)
	default:
		return volumeSourceError(http.StatusNotFound, "volume operation not found"), nil
	}
}

func (source volumeInterfaceSource) volumeSnapshotResult(value any, err error) (httpinterface.InterfaceResponse, error) {
	if err != nil {
		return volumeMutationError(err), nil
	}
	return volumeSourceJSON(http.StatusOK, value)
}

func decodeVolumePayload(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func volumeSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func volumeMutationError(err error) httpinterface.InterfaceResponse {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, ErrPocketVolumeNotFound), errors.Is(err, ErrPocketVolumeSnapshotNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrPocketVolumeInUse):
		status = http.StatusConflict
	}
	return volumeSourceError(status, err.Error())
}

func volumeSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.VolumeSource = volumeInterfaceSource{}
