package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

// organizerIntent is the provider-neutral desired-state document passed to an
// organizer plugin. Organizer Items own their configuration and state; the
// intent contains the Pocket Items that the selected organizer may reconcile.
type organizerIntent struct {
	PocketID        string           `json:"pocketId"`
	ApplicationID   string           `json:"applicationId,omitempty"`
	Name            string           `json:"name,omitempty"`
	OrganizerItemID string           `json:"organizerItemId"`
	Organizer       *PocketOrganizer `json:"organizer"`
	Items           []PocketItem     `json:"items"`
}

func (s *Supervisor) reconcilePocketOrganizer(ctx context.Context, pocket PocketRecord) error {
	for _, item := range pocket.Items {
		if item.Kind != PocketItemOrganizer {
			continue
		}
		if err := s.reconcilePocketOrganizerItem(ctx, pocket, item); err != nil {
			return err
		}
	}
	return nil
}

func pocketOrganizerFromItem(item PocketItem) *PocketOrganizer {
	return &PocketOrganizer{
		Plugin: clonePluginReference(item.Plugin), Provider: item.Provider, Component: item.Component,
		Project: item.Project, CWD: item.CWD, Approval: item.Approval,
		DesiredStatus: item.DesiredStatus, Configuration: clonePocketConfiguration(item.Configuration),
	}
}

func (s *Supervisor) reconcilePocketOrganizerItem(ctx context.Context, pocket PocketRecord, item PocketItem) error {
	if isBuilderInstallerOrganizer(item) {
		return s.reconcilePocketBuilderInstaller(ctx, pocket, item)
	}
	if isPocketCommandOrganizer(item) {
		return s.reconcilePocketCommandOrganizer(ctx, pocket, item)
	}
	organizer := pocketOrganizerFromItem(item)
	plugin, ok := s.organizerPlugin(organizer)
	if !ok {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusUnsupported, "organizer plugin is not installed")
	}
	invoker, ok := plugin.(PluginInvoker)
	if !ok {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusUnsupported, fmt.Sprintf("organizer plugin %q does not support lifecycle invocations", plugin.ID()))
	}

	intent, fingerprint, err := marshalOrganizerIntent(pocket, item.ID, organizer)
	if err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "encode organizer intent: "+err.Error())
	}
	state := PocketOrganizerState{Status: StatusStopped}
	if item.OrganizerState != nil {
		state = clonePocketOrganizerState(*item.OrganizerState)
	}
	if organizer.DesiredStatus == string(StatusStopped) {
		if state.Status == StatusStopped || state.Status == "" {
			return nil
		}
		if organizerRequiresApproval(organizer) {
			if err := s.requirePocketOrganizerItemApproval(pocket, item.ID, state, fingerprint, pluginprotocol.OperationRemove); err != nil {
				return err
			}
			updated, _ := s.store.GetPocketRecord(pocket.PocketID)
			state = pocketOrganizerItemState(updated, item.ID)
			if state.ApprovalStatus != OrganizerApprovalApproved {
				return nil
			}
		}
		result, err := s.invokeOrganizer(ctx, invoker, pocket, item, organizer, intent, pluginprotocol.OperationRemove)
		return s.finishPocketOrganizerItem(pocket, item.ID, state, result, err, StatusStopped, "organizer removed target state", "")
	}

	if state.Fingerprint != fingerprint || state.Status == StatusFailed || state.Status == StatusUnsupported || state.Status == StatusStopped {
		for _, operation := range []string{pluginprotocol.OperationValidate, pluginprotocol.OperationPlan} {
			if !containsPluginCapability(plugin.Descriptor().Capabilities, operation) {
				continue
			}
			result, err := s.invokeOrganizer(ctx, invoker, pocket, item, organizer, intent, operation)
			if err != nil {
				return s.finishPocketOrganizerItem(pocket, item.ID, state, result, err, StatusFailed, "organizer "+operation+" failed", "")
			}
			state = organizerStateFromResult(state, result, StatusStarting, "organizer "+operation+" completed", fingerprint)
			if _, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state); err != nil {
				return err
			}
		}
	}
	if organizerRequiresApproval(organizer) {
		if err := s.requirePocketOrganizerItemApproval(pocket, item.ID, state, fingerprint, pluginprotocol.OperationApply); err != nil {
			return err
		}
		updated, _ := s.store.GetPocketRecord(pocket.PocketID)
		state = pocketOrganizerItemState(updated, item.ID)
		if state.ApprovalStatus != OrganizerApprovalApproved {
			return nil
		}
	}
	if state.Status != StatusRunning {
		result, err := s.invokeOrganizer(ctx, invoker, pocket, item, organizer, intent, pluginprotocol.OperationApply)
		return s.finishPocketOrganizerItem(pocket, item.ID, state, result, err, StatusRunning, "organizer applied target state", fingerprint)
	}
	if !containsPluginCapability(plugin.Descriptor().Capabilities, pluginprotocol.OperationObserve) {
		return nil
	}
	result, err := s.invokeOrganizer(ctx, invoker, pocket, item, organizer, intent, pluginprotocol.OperationObserve)
	return s.finishPocketOrganizerItem(pocket, item.ID, state, result, err, StatusRunning, "organizer observed target state", fingerprint)
}

func pocketOrganizerItemState(pocket PocketRecord, itemID string) PocketOrganizerState {
	for _, item := range pocket.Items {
		if item.ID == itemID && item.OrganizerState != nil {
			return clonePocketOrganizerState(*item.OrganizerState)
		}
	}
	return PocketOrganizerState{Status: StatusStopped}
}

func organizerRequiresApproval(organizer *PocketOrganizer) bool {
	return organizer == nil || organizer.Approval != "automatic"
}

func (s *Supervisor) requirePocketOrganizerItemApproval(pocket PocketRecord, itemID string, state PocketOrganizerState, fingerprint, action string) error {
	if state.ApprovalAction == action && state.Fingerprint == fingerprint {
		switch state.ApprovalStatus {
		case OrganizerApprovalApproved:
			return nil
		case OrganizerApprovalRejected:
			state.Status = StatusApprovalRequired
			state.Message = "organizer " + action + " was rejected"
			state.UpdatedAt = time.Now().UTC()
			_, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, itemID, state)
			return err
		case OrganizerApprovalPending:
			return nil
		}
	}
	state.Status = StatusApprovalRequired
	state.Message = "organizer " + action + " requires approval"
	state.Fingerprint = fingerprint
	state.ApprovalAction = action
	state.ApprovalID = organizerApprovalID(pocket.PocketID, itemID, fingerprint, action)
	state.ApprovalStatus = OrganizerApprovalPending
	state.UpdatedAt = time.Now().UTC()
	_, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, itemID, state)
	return err
}

func organizerApprovalID(pocketID, itemID, fingerprint, action string) string {
	digest := sha256.Sum256([]byte("xallet:organizer-approval/v2:" + pocketID + ":" + itemID + ":" + fingerprint + ":" + action))
	return "organizer-" + hex.EncodeToString(digest[:12])
}

func (s *Supervisor) organizerPlugin(organizer *PocketOrganizer) (Plugin, bool) {
	if organizer == nil || s.plugins == nil {
		return nil, false
	}
	if organizer.Plugin != nil && strings.TrimSpace(organizer.Plugin.Source) != "" {
		if plugin, ok := s.plugins.GetVersion(organizer.Plugin.Source, organizer.Plugin.Version); ok {
			return plugin, true
		}
	}
	if component := strings.TrimSpace(organizer.Component); component != "" {
		if plugin, ok := s.plugins.Get(component); ok {
			return plugin, true
		}
	}
	return s.plugins.Get(organizer.Provider)
}

func (s *Supervisor) invokeOrganizer(ctx context.Context, plugin PluginInvoker, pocket PocketRecord, item PocketItem, organizer *PocketOrganizer, intent json.RawMessage, operation string) (pluginprotocol.Result, error) {
	load := Manifest{ID: "organizer:" + pocket.PocketID + ":" + item.ID, ServiceID: firstNonEmpty(item.Source, pocket.Name, pocket.PocketID), ApplicationID: pocket.ApplicationID}
	if len(item.LoadIDs) > 0 {
		if materialized, found := s.store.GetRuntimeManifest(item.LoadIDs[0]); found {
			load = materialized
		}
	}
	return plugin.Invoke(ctx, PluginInvocation{
		Operation: operation,
		Kind:      pluginprotocol.KindOrganizer,
		Load:      load,
		Driver:    driverForPocketOrganizer(organizer), PocketID: pocket.PocketID, Intent: append(json.RawMessage(nil), intent...),
	})
}

func driverForPocketOrganizer(organizer *PocketOrganizer) *Driver {
	driver := &Driver{Kind: DriverDeployCommand, Provider: organizer.Provider, Component: organizer.Component, Project: organizer.Project, CWD: organizer.CWD}
	if organizer.Plugin != nil {
		driver.Component = firstNonEmpty(organizer.Plugin.Source, driver.Component)
		driver.PluginVersion = organizer.Plugin.Version
	}
	return driver
}

func marshalOrganizerIntent(pocket PocketRecord, itemID string, organizer *PocketOrganizer) (json.RawMessage, string, error) {
	allItems := clonePocketItems(pocket.Items)
	items := make([]PocketItem, 0, len(allItems))
	for _, item := range allItems {
		if item.ID != itemID && item.Organizer != itemID {
			continue
		}
		item.OrganizerState = nil
		items = append(items, item)
	}
	payload, err := json.Marshal(organizerIntent{PocketID: pocket.PocketID, ApplicationID: pocket.ApplicationID, Name: pocket.Name, OrganizerItemID: itemID, Organizer: clonePocketOrganizer(organizer), Items: items})
	if err != nil {
		return nil, "", err
	}
	digest := sha256.Sum256(payload)
	return payload, hex.EncodeToString(digest[:]), nil
}

func (s *Supervisor) setPocketOrganizerItemFailure(pocket PocketRecord, itemID string, status LoadStatus, message string) error {
	state := pocketOrganizerItemState(pocket, itemID)
	state.Status = status
	state.Message = message
	state.UpdatedAt = time.Now().UTC()
	_, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, itemID, state)
	return err
}

func (s *Supervisor) finishPocketOrganizerItem(pocket PocketRecord, itemID string, previous PocketOrganizerState, result pluginprotocol.Result, invokeErr error, successStatus LoadStatus, fallbackMessage, fingerprint string) error {
	if invokeErr != nil {
		return s.setPocketOrganizerItemFailure(pocket, itemID, StatusFailed, invokeErr.Error())
	}
	state := organizerStateFromResult(previous, result, successStatus, fallbackMessage, fingerprint)
	if _, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, itemID, state); err != nil {
		return err
	}
	s.reconcileOrganizerLoads(pocket, itemID, result, successStatus)
	return nil
}

// reconcileOrganizerLoads projects an organizer's remote resource observation
// onto the Loads of the Items assigned to it. Those Loads are deliberately not
// sent through local runtime adapters.
func (s *Supervisor) reconcileOrganizerLoads(pocket PocketRecord, organizerID string, result pluginprotocol.Result, fallback LoadStatus) {
	resources := map[string]pluginprotocol.ResourceObservation{}
	if result.Observation != nil {
		for _, resource := range result.Observation.Resources {
			if strings.TrimSpace(resource.ItemID) != "" {
				resources[resource.ItemID] = resource
			}
		}
	}
	for _, item := range pocket.Items {
		if item.Kind == PocketItemOrganizer || item.Organizer != organizerID {
			continue
		}
		status := fallback
		nativeID, endpoint, health := "", "", ""
		if resource, ok := resources[item.ID]; ok {
			if parsed := organizerLoadStatus(resource.Status); parsed != "" {
				status = parsed
			}
			nativeID, endpoint, health = resource.NativeID, resource.Endpoint, resource.Health
		}
		message := result.Message
		if message == "" {
			message = "remote Load observed by organizer Item " + organizerID
		}
		for _, loadID := range item.LoadIDs {
			s.store.SetRemoteLoadObservation(loadID, status, message, nativeID, endpoint, health)
		}
	}
}

func organizerLoadStatus(value string) LoadStatus {
	switch LoadStatus(strings.ToLower(strings.TrimSpace(value))) {
	case StatusStopped, StatusStarting, StatusRunning, StatusFailed, StatusUnsupported, StatusApprovalRequired:
		return LoadStatus(strings.ToLower(strings.TrimSpace(value)))
	default:
		return ""
	}
}

func organizerStateFromResult(previous PocketOrganizerState, result pluginprotocol.Result, fallbackStatus LoadStatus, fallbackMessage, fingerprint string) PocketOrganizerState {
	status := fallbackStatus
	switch LoadStatus(strings.ToLower(strings.TrimSpace(result.Status))) {
	case StatusStopped, StatusStarting, StatusRunning, StatusFailed, StatusUnsupported:
		status = LoadStatus(strings.ToLower(strings.TrimSpace(result.Status)))
	}
	message := fallbackMessage
	if strings.TrimSpace(result.Message) != "" {
		message = result.Message
	}
	now := time.Now().UTC()
	state := previous
	state.Status, state.Message = status, message
	if strings.TrimSpace(result.NativeID) != "" {
		state.NativeID = result.NativeID
	}
	if strings.TrimSpace(result.Endpoint) != "" {
		state.Endpoint = result.Endpoint
	}
	if fingerprint != "" {
		state.Fingerprint = fingerprint
	}
	if result.Observation != nil {
		state.Observation = PocketOrganizerObservation{ResourceCount: result.Observation.ResourceCount, DesiredCount: result.Observation.DesiredCount, ReadyCount: result.Observation.ReadyCount, NativeIDs: append([]string(nil), result.Observation.NativeIDs...)}
	}
	state.ObservedAt, state.UpdatedAt = now, now
	return state
}
