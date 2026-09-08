package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type pocketItemActionInterfaceSource struct{ server *Server }

func (source pocketItemActionInterfaceSource) ApplyPocketItemAction(_ context.Context, request httpinterface.PocketItemActionRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket Item source unavailable")
	}
	control := source.server.store.ControlPlane()
	if control == nil {
		return pocketItemSourceError(http.StatusServiceUnavailable, "item use resolution unavailable"), nil
	}
	if request.Use != "link" {
		return pocketItemSourceError(http.StatusBadRequest, "unsupported Item use"), nil
	}
	var target LinkBindingSelectionInput
	if len(request.Target) != 0 && string(request.Target) != "null" {
		if err := json.NewDecoder(bytes.NewReader(request.Target)).Decode(&target); err != nil {
			return pocketItemSourceError(http.StatusBadRequest, "invalid Item target"), nil
		}
	}
	var payload any
	if len(request.Payload) != 0 && string(request.Payload) != "null" {
		if err := json.NewDecoder(bytes.NewReader(request.Payload)).Decode(&payload); err != nil {
			return pocketItemSourceError(http.StatusBadRequest, "invalid Item payload"), nil
		}
	}
	var err error
	switch request.Action {
	case "select-use":
		_, err = control.SelectLinkBinding(request.PocketID, request.ItemID, target)
	case "approve-use":
		_, err = control.DecideLinkBinding(request.PocketID, request.ItemID, true)
	case "reject-use":
		_, err = control.DecideLinkBinding(request.PocketID, request.ItemID, false)
	case "release-use":
		err = control.ReleaseLinkBinding(request.PocketID, request.ItemID)
	case "invoke":
		_, err = control.QueueLinkCommand(request.PocketID, request.ItemID, request.Capability, payload)
	default:
		return pocketItemSourceError(http.StatusBadRequest, "unsupported Item action"), nil
	}
	if err != nil {
		return pocketItemSourceError(http.StatusBadRequest, err.Error()), nil
	}
	source.server.supervisor.WakeReconciler()
	return source.itemResponse(request.PocketID, request.ItemID, http.StatusOK)
}

func (source pocketItemActionInterfaceSource) GetPocketItemOrganizer(_ context.Context, request httpinterface.PocketSubresourceRequest) (httpinterface.InterfaceResponse, error) {
	view, ok := source.server.store.GetPocketView(request.PocketID)
	if !ok {
		return pocketItemSourceError(http.StatusNotFound, "pocket not found"), nil
	}
	for _, item := range view.Items {
		if item.ID == request.ItemID && item.Kind == PocketItemOrganizer {
			return pocketItemSourceJSON(http.StatusOK, map[string]any{"pocketId": request.PocketID, "itemId": request.ItemID, "item": item, "state": item.OrganizerState})
		}
	}
	return pocketItemSourceError(http.StatusNotFound, "organizer Item not found"), nil
}

func (source pocketItemActionInterfaceSource) DecidePocketItemOrganizer(_ context.Context, request httpinterface.PocketItemOrganizerRequest) (httpinterface.InterfaceResponse, error) {
	view, ok := source.server.store.GetPocketView(request.PocketID)
	if !ok {
		return pocketItemSourceError(http.StatusNotFound, "pocket not found"), nil
	}
	approvalID := ""
	for _, item := range view.Items {
		if item.ID == request.ItemID && item.Kind == PocketItemOrganizer {
			if item.OrganizerState != nil {
				approvalID = item.OrganizerState.ApprovalID
			}
			break
		}
	}
	value, err := source.server.store.DecidePocketItemOrganizerApproval(request.PocketID, request.ItemID, approvalID, request.Decision == "approve")
	if errors.Is(err, ErrPocketNotFound) {
		return pocketItemSourceError(http.StatusNotFound, "pocket not found"), nil
	}
	if err != nil {
		return pocketItemSourceError(http.StatusConflict, err.Error()), nil
	}
	source.server.supervisor.WakeReconciler()
	updated, _ := source.server.store.GetPocketView(value.PocketID)
	return pocketItemSourceJSON(http.StatusAccepted, updated)
}

func (source pocketItemActionInterfaceSource) itemResponse(pocketID, itemID string, status int) (httpinterface.InterfaceResponse, error) {
	view, ok := source.server.pocketViewWithRuntime(pocketID)
	if !ok {
		return pocketItemSourceError(http.StatusNotFound, "pocket Item not found"), nil
	}
	for _, item := range view.Items {
		if item.ID == itemID {
			return pocketItemSourceJSON(status, map[string]any{"pocketId": pocketID, "item": item})
		}
	}
	return pocketItemSourceError(http.StatusNotFound, "pocket Item not found"), nil
}

func pocketItemSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func pocketItemSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.PocketItemActionSource = pocketItemActionInterfaceSource{}
